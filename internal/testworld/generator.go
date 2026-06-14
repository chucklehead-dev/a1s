package testworld

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"

	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/refs"
	"gopkg.in/yaml.v3"
)

type GenerateOptions struct {
	Seed        int64
	Profile     string
	CorpusDir   string
	TypeCount   int
	RowsPerType int
	// Features pins the swarm feature vector instead of drawing it from the
	// seed. Only honored when Profile is ProfileSwarm.
	Features *SwarmFeatures
	// ProvisioningVariants relabels generated schema fixtures with the
	// non-default CloudFormation provisioning behaviors (the second type
	// becomes IMMUTABLE, the third NON_PROVISIONABLE) and appends a synthetic
	// schema-less type whose DescribeType returns no Schema document. Forces
	// at least three corpus types so every variant has a slot.
	ProvisioningVariants bool
	// RelationPair replaces the seeded type selection with a deterministic
	// (source, target) corpus pair carrying a jumpable reference in the
	// embedded catalog (internal/refs), and seeds every source detail's
	// reference property with an existing target identifier from the same
	// scope. Recorded on World.Relation. Independent of the swarm feature
	// vector so existing swarm seeds keep their worlds.
	RelationPair bool
	// SecondaryRelationPair is the non-jumpable counterpart used by demos that
	// need to exercise related-reference list-scan fallback: the selected pair
	// carries a top-level secondary-key reference with a pinned targetPath.
	SecondaryRelationPair bool
	// Alarms seeds the deterministic CloudWatch alarm fixtures (two alarms in
	// ALARM state with StateUpdate history, one OK) for the alarm badge and
	// the :alarms stream source. Opt-in: an always-on ALARM badge would
	// repaint every existing harness frame.
	Alarms bool
	// DemoStory selects an opt-in story driver layered onto the generated
	// world. It is intended for README/VHS narratives, not broad fuzzing.
	DemoStory string
}

func Generate(opts GenerateOptions) (World, error) {
	profile := opts.Profile
	if profile == "" {
		if opts.DemoStory != "" {
			profile = ProfileDemo
		} else {
			profile = ProfileListBasic
		}
	}
	if !knownProfile(profile) {
		return World{}, fmt.Errorf("unknown swarm profile %q", profile)
	}
	if opts.DemoStory != "" && opts.DemoStory != DemoStoryIngest {
		return World{}, fmt.Errorf("unknown demo story %q", opts.DemoStory)
	}
	seed := opts.Seed
	if seed == 0 {
		seed = 1
	}
	rng := rand.New(rand.NewSource(seed))
	// The feature vector is drawn FIRST so it is a pure function of the seed
	// regardless of later corpus-dependent draws.
	var features *SwarmFeatures
	if profile == ProfileSwarm {
		f := rollSwarmFeatures(rng, opts.Features)
		features = &f
	}
	typeCount := opts.TypeCount
	if typeCount <= 0 {
		typeCount = typeCountForProfile(profile)
		if features != nil && features.ManyTypes {
			typeCount = 3
		}
	}
	rowsPerType := opts.RowsPerType
	if rowsPerType <= 0 {
		rowsPerType = rowsForProfile(profile)
		if features != nil && features.ManyRows {
			rowsPerType = 12
		}
	}
	if opts.ProvisioningVariants && typeCount < 3 {
		typeCount = 3
	}

	corpus, err := LoadCorpus(CorpusOptions{Dir: opts.CorpusDir})
	if err != nil {
		return World{}, err
	}
	selected := pickTypes(corpus, rng, profile, typeCount)
	var relationRef refs.Ref
	if opts.RelationPair && opts.SecondaryRelationPair {
		return World{}, fmt.Errorf("RelationPair and SecondaryRelationPair are mutually exclusive")
	}
	if opts.RelationPair || opts.SecondaryRelationPair {
		source, target, pairRef, err := relationPairTypes(corpus, opts.SecondaryRelationPair)
		if err != nil {
			return World{}, err
		}
		// Source first: it becomes the oracle's active type, so the world
		// resumes straight into the listing the jump starts from.
		selected = []CorpusType{source, target}
		relationRef = pairRef
	}
	if len(selected) == 0 {
		return World{}, fmt.Errorf("no types selected")
	}

	world := World{
		Seed:         seed,
		SwarmProfile: profile,
		Features:     features,
		DemoStory:    opts.DemoStory,
		Accounts:     []Account{{ID: "111111111111", Name: "Mock"}},
		Regions:      []string{"us-east-1"},
		Oracle: Oracle{
			IdentifiersByKey: map[string][]string{},
			DetailKeys:       map[string][]string{},
			Aliases:          map[string]string{},
		},
		AWSMock: AWSMock{
			RequireSignedRequests: true,
			// ssooidc and sso are modeled for credential-creation demo flows
			// (device auth, account/role listing); logs and cloudtrail for the
			// event-stream pane and the scope change watch; cloudwatch for the
			// metrics pane; lambda for Lambda invoke; browse-only runs simply
			// never call them.
			AllowedServices: []string{"sts", "cloudformation", "cloudcontrol", "ssooidc", "sso", "account", "logs", "cloudtrail", "cloudwatch", "lambda", "kinesis", "s3"},
			ExpectedCalls: []ExpectedCall{
				{Service: "sts", Operation: "GetCallerIdentity", Min: 1},
				{Service: "cloudformation", Operation: "DescribeType", Min: 1},
				{Service: "cloudcontrol", Operation: "ListResources", Min: 1},
			},
		},
	}
	if profile != ProfileSwarm && profile != ProfileDemo {
		// ListTypes fires only when the resource-type picker opens. Curated
		// profiles always drive it; a swarm action subset may never reach
		// the picker (that omission is the point), and a demo recording
		// scripts one specific flow that may never open it either, so
		// neither can require it.
		world.AWSMock.ExpectedCalls = append(world.AWSMock.ExpectedCalls,
			ExpectedCall{Service: "cloudformation", Operation: "ListTypes", Min: 1})
	}
	if profile == ProfileGroupErrors || (features != nil && features.MultiRegion) {
		world.Regions = []string{"us-east-1", "us-west-2"}
	}

	for i, doc := range selected {
		alias := fmt.Sprintf("tw%d", i)
		if i == 0 {
			alias = aliasForType(doc.TypeName)
		}
		world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: doc.TypeName, Alias: alias})
		world.Schemas = append(world.Schemas, SchemaFixture{
			TypeName:         doc.TypeName,
			ProvisioningType: doc.ProvisioningType,
			Schema:           string(doc.Schema),
		})
		world.Oracle.Aliases[alias] = doc.TypeName
		if i == 0 {
			world.Oracle.ActiveType = doc.TypeName
			world.Oracle.ExpectedColumns = preferredColumns(doc, 4)
		}
	}
	if opts.ProvisioningVariants {
		applyProvisioningVariants(&world)
	}

	for _, region := range world.Regions {
		scope := scopeID(region)
		for i, doc := range selected {
			if profile == ProfileGroupErrors && region == "us-west-2" && i == 0 {
				world.Errors = append(world.Errors, MockError{
					Service:   "cloudcontrol",
					Operation: "ListResources",
					Scope:     scope,
					Region:    region,
					TypeName:  doc.TypeName,
					Code:      "AccessDeniedException",
					Message:   "mock listing denied for swarm profile",
					Status:    403,
				})
				continue
			}
			if swarmPermanentErrorVictim(features, world.Regions, selected, region, i) {
				world.Errors = append(world.Errors, MockError{
					Service:   "cloudcontrol",
					Operation: "ListResources",
					Scope:     scope,
					Region:    region,
					TypeName:  doc.TypeName,
					Code:      "AccessDeniedException",
					Message:   "mock listing denied by swarm feature",
					Status:    403,
				})
				continue
			}
			pageResources, detailResources := generatedResources(doc, rng, scope, region, rowsPerType, profile)
			world.ListResources = append(world.ListResources,
				listPagesFor(scope, world.Accounts[0].ID, region, doc.TypeName, pageResources, features)...)
			if (profile == ProfileDemo || profile == ProfileListBasic) && doc.TypeName == world.Oracle.ActiveType {
				addStreamEvents(&world, doc.TypeName, scope, region, detailResources)
				recordMetricChartLabels(&world, doc.TypeName)
			}
			for _, detail := range detailResources {
				world.Details = append(world.Details, Detail{
					Scope:      scope,
					AccountID:  world.Accounts[0].ID,
					Region:     region,
					TypeName:   doc.TypeName,
					Identifier: detail.Identifier,
					Properties: detail.Properties,
				})
				world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, detail.Identifier)
				if doc.TypeName == world.Oracle.ActiveType {
					key := scope + "|" + detail.Identifier
					world.Oracle.IdentifiersByKey[scope] = append(world.Oracle.IdentifiersByKey[scope], detail.Identifier)
					world.Oracle.DetailKeys[key] = topKeys(detail.Properties)
					world.Oracle.Identifiers = append(world.Oracle.Identifiers, detail.Identifier)
				}
			}
		}
	}
	if profile == ProfileDetailHeavy {
		world.AWSMock.ExpectedCalls = append(world.AWSMock.ExpectedCalls, ExpectedCall{Service: "cloudcontrol", Operation: "GetResource", Min: 1})
	}
	if features != nil && features.TransientErrors {
		// The SDK retryer should absorb a single throttle transparently; the
		// call report records the extra attempts.
		for _, operation := range []string{"ListResources", "GetResource"} {
			world.Errors = append(world.Errors, MockError{
				Service:   "cloudcontrol",
				Operation: operation,
				Region:    world.Regions[0],
				TypeName:  world.Oracle.ActiveType,
				Code:      "ThrottlingException",
				Message:   "mock throttle: first " + operation + " call fails by swarm feature",
				Status:    400,
				Times:     1,
			})
		}
	}
	if opts.RelationPair || opts.SecondaryRelationPair {
		seedRelation(&world, selected[0], selected[1], relationRef)
	}
	if profile == ProfileDemo {
		// Append a minimal Lambda type to every demo world so the invoke tape
		// can switch to it via the command palette. The real AWS::Lambda::Function
		// schema (33 properties) exceeds safeForBombadil's 28-property limit and
		// is therefore absent from the Bombadil corpus; the demo world carries an
		// inline stub schema with only the four properties needed for the invoke
		// and log-stream flows.
		addDemoLambdaType(&world, rng)
		// Append a minimal Kinesis stream type to demo worlds so the shard
		// tailer tape can browse streams and tail seeded records.
		addDemoKinesisType(&world)
		// Append a minimal AWS::S3::Bucket type with bucket rows + a seeded
		// object tree so the demo world can drill the svc/s3 object browser.
		addDemoS3Type(&world)
		// Append a minimal AWS::DynamoDB::Table type so the demo tape can open
		// the query-first viewer. The table fixture carries items + a GSI so
		// query/scan/item-detail flows work against the mock.
		addDemoDynamoType(&world)
		// Append a minimal AWS::SQS::Queue type with seeded messages so the
		// demo tape can open the poll modal and show message bodies.
		addDemoSQSType(&world)
		// Append a minimal AWS::CloudFormation::Stack type so the stack-events
		// tape can open DescribeStackEvents history from a stack row.
		addDemoCloudFormationStackType(&world)
		// Append a minimal AWS::EKS::Cluster type with DescribeCluster fixtures
		// so the EKS handoff tape can launch through a fake k9s binary.
		addDemoEKSType(&world)
		// Seed a Secrets Manager fixture with a FAKE value so the demo world
		// can exercise the value-reveal flow.
		addDemoSecretsFixture(&world)
	}
	// For non-demo profiles: seed DynamoDB table fixtures whenever the world
	// includes AWS::DynamoDB::Table (the DynamoDB viewer's integration tests
	// need query/scan/mutate fixtures in the mock), and seed SQS queue fixtures
	// for any AWS::SQS::Queue rows the corpus picked. Demo profiles seed both
	// via the dedicated addDemoDynamoType / addDemoSQSType calls above.
	if profile != ProfileDemo {
		// Seed SQS queue fixtures so sqs:GetQueueAttributes / ReceiveMessage /
		// DeleteMessage / SendMessage are served for any AWS::SQS::Queue rows the
		// world picked from the corpus (a matching DLQ rides along for redrive
		// testing). Called ONCE: it self-guards by reading the world's SQS list
		// pages, so it no-ops when the type is absent. (A previous version called
		// this once per non-DynamoDB type — duplicating fixtures — and skipped it
		// entirely when AWS::DynamoDB::Table iterated first.)
		addDemoSQSQueues(&world)
		for _, rt := range world.ResourceTypes {
			if rt.TypeName == "AWS::DynamoDB::Table" {
				addDynamoTableFixtures(&world, world.Regions[0])
				break
			}
		}
	}
	// --- SNS (service wave: extras) ---
	// Seed SNS topic fixtures for any AWS::SNS::Topic rows so sns:Publish and
	// sns:GetTopicAttributes are served out of the box.
	addDemoSNSTopics(&world)
	// --- end SNS ---
	// --- Stream sources wave: stack events + alarms ---
	// Stack events ride along for any AWS::CloudFormation::Stack rows the
	// corpus picked (self-guarding); alarm fixtures are opt-in (see the
	// GenerateOptions.Alarms comment).
	addStackEventFixtures(&world)
	if opts.Alarms {
		addAlarmFixtures(&world)
	}
	// --- end stream sources wave ---
	if opts.DemoStory == DemoStoryIngest {
		addIngestDemoWorld(&world)
	}
	world.Config = buildConfig(world)
	if opts.DemoStory == DemoStoryIngest {
		world.Oracle.ActiveScope = "dev-ro"
		world.Oracle.ActiveScopeKind = "region"
	} else if len(world.Regions) > 1 {
		world.Oracle.ActiveScope = "mock-group"
		world.Oracle.ActiveScopeKind = "group"
	} else {
		world.Oracle.ActiveScope = scopeID(world.Regions[0])
		world.Oracle.ActiveScopeKind = "region"
	}
	return world, nil
}

// demoLambdaSchema is a minimal inline schema for AWS::Lambda::Function. The
// real schema has 33 properties and fails safeForBombadil so it is not in the
// Bombadil corpus; this stub carries only the fields needed for the invoke,
// metrics, and log-stream demo flows. It is embedded directly by
// addDemoLambdaType rather than loaded from disk.
const demoLambdaSchema = `{
  "typeName": "AWS::Lambda::Function",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/FunctionName"],
  "readOnlyProperties": ["/properties/Arn"],
  "properties": {
    "FunctionName": {"type": "string"},
    "Runtime":      {"type": "string"},
    "Handler":      {"type": "string"},
    "Role":         {"type": "string"}
  },
  "handlers": {"read": {}, "list": {}, "create": {}, "update": {}, "delete": {}}
}`

// demoLambdaAlias is the command-palette alias for the demo Lambda type.
const demoLambdaAlias = "lambda-function"

// addDemoLambdaType appends a minimal AWS::Lambda::Function type to a demo
// world. It generates demo-friendly function names, adds CloudControl list and
// detail fixtures, seeds LambdaFunctionFixtures for mock lambda:Invoke
// responses, and registers the type alias so the invoke tape can switch to it
// via `:lambda-function` in the command palette.
func addDemoLambdaType(world *World, rng *rand.Rand) {
	const typeName = "AWS::Lambda::Function"
	region := world.Regions[0]
	scope := scopeID(region)

	// Minimal CorpusType for generating rows (no full schema parse needed).
	doc := CorpusType{
		TypeName:          typeName,
		PrimaryIdentifier: []string{"/properties/FunctionName"},
		Properties: map[string]any{
			"FunctionName": map[string]any{"type": "string"},
			"Runtime":      map[string]any{"type": "string"},
			"Handler":      map[string]any{"type": "string"},
			"Role":         map[string]any{"type": "string"},
		},
	}

	const rowsPerType = 4
	pageResources, detailResources := generatedResources(doc, rng, scope, region, rowsPerType, ProfileDemo)

	// Register the type in the world (schema, alias, oracle).
	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoLambdaAlias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoLambdaSchema,
	})
	world.Oracle.Aliases[demoLambdaAlias] = typeName

	// List and detail fixtures for CloudControl browse.
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: world.Accounts[0].ID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
	for _, detail := range detailResources {
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  world.Accounts[0].ID,
			Region:     region,
			TypeName:   typeName,
			Identifier: detail.Identifier,
			Properties: detail.Properties,
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, detail.Identifier)
	}

	// Lambda invoke fixtures: the mock echoes the request payload.
	for _, detail := range detailResources {
		world.LambdaFunctions = append(world.LambdaFunctions, LambdaFunctionFixture{
			Region:          region,
			FunctionName:    detail.Identifier,
			ExecutedVersion: "$LATEST",
		})
	}
}

// demoKinesisSchema is a minimal inline schema for AWS::Kinesis::Stream.
const demoKinesisSchema = `{
  "typeName": "AWS::Kinesis::Stream",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/Name"],
  "readOnlyProperties": ["/properties/Arn"],
  "properties": {
    "Name":          {"type": "string"},
    "ShardCount":    {"type": "integer"},
    "StreamModeDetails": {"type": "object"}
  },
  "handlers": {"read": {}, "list": {}, "create": {}, "update": {}, "delete": {}}
}`

// demoKinesisAlias is the command-palette alias for the demo Kinesis type.
const demoKinesisAlias = "kinesis-stream"

// addDemoKinesisType appends a minimal AWS::Kinesis::Stream type to a demo
// world. It generates two named streams with two shards each, seeds
// KinesisShardFixtures and KinesisRecordFixtures so the shard tailer tape
// can browse, select shards, and tail seeded records.
func addDemoKinesisType(world *World) {
	const typeName = "AWS::Kinesis::Stream"
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID

	streamNames := []string{"demo-events", "demo-logs"}
	var pageResources []Resource
	for _, name := range streamNames {
		props, _ := json.Marshal(map[string]any{
			"Name":       name,
			"ShardCount": 2,
		})
		pageResources = append(pageResources, Resource{Identifier: name, Properties: string(props)})
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  accountID,
			Region:     region,
			TypeName:   typeName,
			Identifier: name,
			Properties: string(props),
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, name)

		// Two shards per stream.
		shardIDs := []string{
			"shardId-000000000000",
			"shardId-000000000001",
		}
		for _, shardID := range shardIDs {
			world.KinesisShards = append(world.KinesisShards, KinesisShardFixture{
				StreamName: name,
				Region:     region,
				ShardID:    shardID,
			})
			// Five seeded records per shard.
			for i := 0; i < 5; i++ {
				world.KinesisRecords = append(world.KinesisRecords, KinesisRecordFixture{
					StreamName:    name,
					Region:        region,
					ShardID:       shardID,
					SequenceIndex: i,
					PartitionKey:  fmt.Sprintf("pk-%d", i),
					Data:          fmt.Sprintf(`{"stream":%q,"shard":%q,"seq":%d}`, name, shardID, i),
				})
			}
		}
	}

	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoKinesisAlias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoKinesisSchema,
	})
	world.Oracle.Aliases[demoKinesisAlias] = typeName
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
}

// addDynamoTableFixtures seeds a representative DynamoDB table with items and a
// GSI into the world for the DynamoDB viewer integration tests. It also
// registers "dynamodb" in AllowedServices and populates Oracle.DynamoTables.
// Called whenever the world includes AWS::DynamoDB::Table.
func addDynamoTableFixtures(world *World, region string) {
	tableName := "mock-items"
	fixture := DynamoTableFixture{
		Region:    region,
		TableName: tableName,
		PK:        "pk",
		PKType:    "S",
		SK:        "sk",
		SKType:    "S",
		GSIs: []DynamoGSIFixture{
			{Name: "gsi-by-type", PK: "itemType", PKType: "S"},
		},
		Items: []DynamoItemFixture{
			{Attrs: map[string]any{
				"pk":       map[string]any{"S": "user#1"},
				"sk":       map[string]any{"S": "profile"},
				"name":     map[string]any{"S": "Alice"},
				"itemType": map[string]any{"S": "user"},
				"status":   map[string]any{"S": "active"},
			}},
			{Attrs: map[string]any{
				"pk":       map[string]any{"S": "user#1"},
				"sk":       map[string]any{"S": "settings"},
				"theme":    map[string]any{"S": "dark"},
				"itemType": map[string]any{"S": "settings"},
			}},
			{Attrs: map[string]any{
				"pk":       map[string]any{"S": "user#2"},
				"sk":       map[string]any{"S": "profile"},
				"name":     map[string]any{"S": "Bob"},
				"itemType": map[string]any{"S": "user"},
				"status":   map[string]any{"S": "inactive"},
			}},
		},
	}
	world.DynamoTables = append(world.DynamoTables, fixture)
	// Make dynamodb reachable through the mock's allowed-service gate.
	found := false
	for _, svc := range world.AWSMock.AllowedServices {
		if svc == "dynamodb" {
			found = true
			break
		}
	}
	if !found {
		world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "dynamodb")
	}
	// Oracle for integration assertions.
	world.Oracle.DynamoTables = append(world.Oracle.DynamoTables, DynamoTableOracle{
		TableName: tableName,
		PK:        "pk",
		SK:        "sk",
		ItemKeys:  []string{"user#1", "user#1", "user#2"}, // PK values in fixture order
	})
}

// addDemoSQSQueues seeds SQS queue fixtures for any AWS::SQS::Queue rows in
// the demo world. Each queue gets a paired DLQ; both are seeded with a few
// messages so the SQS poll modal has something to display out of the box.
// The fixture URLs follow the standard SQS URL shape so sqsARNFromURL can
// infer the ARN and redrive tests can exercise StartMessageMoveTask.
func addDemoSQSQueues(world *World) {
	const typeName = "AWS::SQS::Queue"
	if len(world.Regions) == 0 || len(world.Accounts) == 0 {
		return
	}
	region := world.Regions[0]
	account := world.Accounts[0].ID

	// Find all list-page resources for AWS::SQS::Queue in this scope.
	// The identifier for SQS::Queue is the QueueUrl.
	scope := scopeID(region)
	var queueURLs []string
	for _, page := range world.ListResources {
		if page.TypeName != typeName || page.Scope != scope {
			continue
		}
		for _, r := range page.Resources {
			queueURLs = append(queueURLs, r.Identifier)
		}
	}

	if len(queueURLs) == 0 {
		// AWS::SQS::Queue was not selected for this demo world's corpus; nothing
		// to seed.
		return
	}

	// For each queue URL, create a fixture (standard) + a DLQ fixture.
	// Base URL pattern: https://sqs.<region>.amazonaws.com/<account>/<name>
	// The generated identifiers may already BE valid URLs from generatedResources;
	// if not we mint a valid URL now.
	for i, queueURL := range queueURLs {
		queueName := sqsNameFromURL(queueURL)
		if queueName == "" {
			queueName = fmt.Sprintf("demo-queue-%02d", i+1)
		}
		dlqName := queueName + "-dlq"
		canonURL := fmt.Sprintf("https://sqs.%s.amazonaws.com/%s/%s", region, account, queueName)
		dlqURL := fmt.Sprintf("https://sqs.%s.amazonaws.com/%s/%s", region, account, dlqName)
		dlqARN := fmt.Sprintf("arn:aws:sqs:%s:%s:%s", region, account, dlqName)

		world.SQSQueues = append(world.SQSQueues,
			SQSQueueFixture{
				Region:            region,
				QueueURL:          canonURL,
				QueueARN:          fmt.Sprintf("arn:aws:sqs:%s:%s:%s", region, account, queueName),
				IsFIFO:            false,
				VisibilityTimeout: 30,
				Messages: []SQSMessageFixture{
					{
						MessageID:     "msg-demo-" + fmt.Sprintf("%02d", i+1) + "-a",
						Body:          `{"event":"order-placed","orderId":"` + queueName + `-001"}`,
						SentTimestamp: 1700000000000 + int64(i)*1000,
					},
					{
						MessageID:     "msg-demo-" + fmt.Sprintf("%02d", i+1) + "-b",
						Body:          `{"event":"payment-processed","orderId":"` + queueName + `-001"}`,
						SentTimestamp: 1700000001000 + int64(i)*1000,
					},
				},
			},
			// Paired DLQ (empty — real dead letters arrive via redrive).
			SQSQueueFixture{
				Region:            region,
				QueueURL:          dlqURL,
				QueueARN:          dlqARN,
				IsFIFO:            false,
				VisibilityTimeout: 30,
				Messages:          nil,
			},
		)
	}
}

// sqsNameFromURL extracts the queue name from an SQS URL, returning "" if the
// URL does not follow the standard shape.
func sqsNameFromURL(u string) string {
	// Standard: https://sqs.<region>.amazonaws.com/<account>/<name>
	// Generated identifiers may be bare names or non-URL strings.
	rest := strings.TrimPrefix(u, "https://")
	slash := strings.Index(rest, "/")
	if slash < 0 {
		return ""
	}
	path := rest[slash+1:]
	parts := strings.SplitN(path, "/", 2)
	if len(parts) == 2 {
		return parts[1]
	}
	return ""
}

// demoS3Schema is a minimal inline schema for AWS::S3::Bucket carrying only the
// BucketName identifier the object browser needs.
const demoS3Schema = `{
  "typeName": "AWS::S3::Bucket",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/BucketName"],
  "properties": {
    "BucketName": {"type": "string"}
  },
  "handlers": {"read": {}, "list": {}, "create": {}, "update": {}, "delete": {}}
}`

// demoS3Alias is the command-palette alias for the demo S3 type.
const demoS3Alias = "s3-bucket"

// addDemoS3Type appends a minimal AWS::S3::Bucket type to a demo world: a couple
// of bucket rows (CloudControl list + detail) plus the seeded S3BucketFixture
// object trees (nested prefixes + objects of varied content types) the svc/s3
// object browser drills into. The bucket identifiers double as the fixture
// names, so an `enter` drill resolves the right object set.
func addDemoS3Type(world *World) {
	const typeName = "AWS::S3::Bucket"
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID

	buckets := []string{"a1s-demo-assets", "a1s-demo-logs"}
	objectsByBucket := map[string][]S3ObjectFixture{
		"a1s-demo-assets": {
			{Key: "README.md", Body: "# a1s demo assets\n", ContentType: "text/markdown"},
			{Key: "config/app.json", Body: `{"name":"a1s","replicas":3}`, ContentType: "application/json"},
			{Key: "config/policy.json", Body: `{"Statement":[{"Effect":"Allow","Action":"s3:GetObject"}]}`, ContentType: "application/json"},
			{Key: "images/logo.bin", Body: "\x89PNG\r\n\x1a\n\x00binary-bytes", ContentType: "application/octet-stream"},
		},
		"a1s-demo-logs": {
			{Key: "2024/01/app.log", Body: "INFO booted\nINFO ready\n", ContentType: "text/plain"},
			{Key: "2024/02/app.log", Body: "WARN slow request\n", ContentType: "text/plain"},
			{Key: "latest.txt", Body: "2024/02/app.log", ContentType: "text/plain"},
		},
	}

	var pageResources []Resource
	for _, name := range buckets {
		props := `{"BucketName":"` + name + `"}`
		pageResources = append(pageResources, Resource{Identifier: name, Properties: props})
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  accountID,
			Region:     region,
			TypeName:   typeName,
			Identifier: name,
			Properties: props,
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, name)
		world.S3Buckets = append(world.S3Buckets, S3BucketFixture{
			Region:  region,
			Name:    name,
			Objects: objectsByBucket[name],
		})
	}

	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoS3Alias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoS3Schema,
	})
	world.Oracle.Aliases[demoS3Alias] = typeName
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
}

// demoDynamoSchema is a minimal inline schema for AWS::DynamoDB::Table.
const demoDynamoSchema = `{
  "typeName": "AWS::DynamoDB::Table",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/TableName"],
  "readOnlyProperties": ["/properties/Arn", "/properties/StreamArn"],
  "properties": {
    "TableName": {"type": "string"},
    "BillingMode": {"type": "string"},
    "TableStatus": {"type": "string"}
  },
  "handlers": {"read": {}, "list": {}, "create": {}, "update": {}, "delete": {}}
}`

// demoDynamoAlias is the command-palette alias for the demo DynamoDB type.
const demoDynamoAlias = "dynamo-table"

// addDemoDynamoType appends a minimal AWS::DynamoDB::Table type to a demo
// world: a couple of table rows (CloudControl list + detail) plus a seeded
// DynamoTableFixture with items + a GSI so the query-first viewer demo tape
// can open the query form, query by PK, view item detail, and exercise the
// GSI selector.
func addDemoDynamoType(world *World) {
	const typeName = "AWS::DynamoDB::Table"
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID

	tableNames := []string{"demo-orders", "demo-users"}
	var pageResources []Resource
	for _, name := range tableNames {
		props := `{"TableName":"` + name + `","BillingMode":"PAY_PER_REQUEST","TableStatus":"ACTIVE"}`
		pageResources = append(pageResources, Resource{Identifier: name, Properties: props})
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  accountID,
			Region:     region,
			TypeName:   typeName,
			Identifier: name,
			Properties: props,
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, name)
	}

	// Seed the first table ("demo-orders") with items + a GSI so all viewer
	// flows (query, scan, GSI select, item detail) have data to show.
	world.DynamoTables = append(world.DynamoTables, DynamoTableFixture{
		Region:    region,
		TableName: "demo-orders",
		PK:        "orderId",
		PKType:    "S",
		SK:        "createdAt",
		SKType:    "S",
		GSIs: []DynamoGSIFixture{
			{Name: "gsi-by-status", PK: "status", PKType: "S"},
		},
		Items: []DynamoItemFixture{
			{Attrs: map[string]any{
				"orderId":   map[string]any{"S": "order-001"},
				"createdAt": map[string]any{"S": "2024-01-15T10:00:00Z"},
				"status":    map[string]any{"S": "shipped"},
				"total":     map[string]any{"N": "42.50"},
				"customer":  map[string]any{"S": "alice"},
			}},
			{Attrs: map[string]any{
				"orderId":   map[string]any{"S": "order-002"},
				"createdAt": map[string]any{"S": "2024-01-16T14:30:00Z"},
				"status":    map[string]any{"S": "pending"},
				"total":     map[string]any{"N": "99.00"},
				"customer":  map[string]any{"S": "bob"},
			}},
			{Attrs: map[string]any{
				"orderId":   map[string]any{"S": "order-003"},
				"createdAt": map[string]any{"S": "2024-01-17T09:15:00Z"},
				"status":    map[string]any{"S": "delivered"},
				"total":     map[string]any{"N": "15.75"},
				"customer":  map[string]any{"S": "alice"},
			}},
		},
	})
	// Also seed the oracle so integration assertions work.
	world.Oracle.DynamoTables = append(world.Oracle.DynamoTables, DynamoTableOracle{
		TableName: "demo-orders",
		PK:        "orderId",
		SK:        "createdAt",
		ItemKeys:  []string{"order-001", "order-002", "order-003"},
	})

	// Make dynamodb reachable through the mock's allowed-service gate.
	found := false
	for _, svc := range world.AWSMock.AllowedServices {
		if svc == "dynamodb" {
			found = true
			break
		}
	}
	if !found {
		world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "dynamodb")
	}

	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoDynamoAlias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoDynamoSchema,
	})
	world.Oracle.Aliases[demoDynamoAlias] = typeName
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
}

// demoSQSSchema is a minimal inline schema for AWS::SQS::Queue.
const demoSQSSchema = `{
  "typeName": "AWS::SQS::Queue",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/QueueUrl"],
  "readOnlyProperties": ["/properties/QueueUrl", "/properties/Arn"],
  "properties": {
    "QueueUrl":         {"type": "string"},
    "QueueName":        {"type": "string"},
    "VisibilityTimeout": {"type": "integer"}
  },
  "handlers": {"read": {}, "list": {}, "create": {}, "update": {}, "delete": {}}
}`

// demoSQSAlias is the command-palette alias for the demo SQS type.
const demoSQSAlias = "sqs-queue"

// addDemoSQSType appends a minimal AWS::SQS::Queue type to a demo world: two
// queue rows (CloudControl list + detail) plus seeded SQSQueueFixtures with
// messages and a paired DLQ, so the poll-modal demo tape can open the form,
// receive messages, peek message bodies, and demonstrate the receiveCount note.
func addDemoSQSType(world *World) {
	const typeName = "AWS::SQS::Queue"
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID

	type queueDef struct {
		name string
		msgs []SQSMessageFixture
	}
	queues := []queueDef{
		{
			name: "demo-jobs",
			msgs: []SQSMessageFixture{
				{
					MessageID:     "msg-jobs-001",
					Body:          `{"job":"resize-image","imageId":"img-4821","size":"800x600"}`,
					SentTimestamp: 1700000000000,
				},
				{
					MessageID:     "msg-jobs-002",
					Body:          `{"job":"send-email","to":"alice@example.com","template":"welcome"}`,
					SentTimestamp: 1700001000000,
				},
				{
					MessageID:     "msg-jobs-003",
					Body:          `{"job":"export-report","reportId":"rpt-991","format":"pdf"}`,
					SentTimestamp: 1700002000000,
				},
			},
		},
		{
			name: "demo-notifications",
			msgs: []SQSMessageFixture{
				{
					MessageID:     "msg-notif-001",
					Body:          `{"type":"order-shipped","orderId":"order-001","carrier":"ups"}`,
					SentTimestamp: 1700003000000,
				},
			},
		},
	}

	var pageResources []Resource
	for _, q := range queues {
		queueURL := fmt.Sprintf("https://sqs.%s.amazonaws.com/%s/%s", region, accountID, q.name)
		queueARN := fmt.Sprintf("arn:aws:sqs:%s:%s:%s", region, accountID, q.name)
		dlqName := q.name + "-dlq"
		dlqURL := fmt.Sprintf("https://sqs.%s.amazonaws.com/%s/%s", region, accountID, dlqName)
		dlqARN := fmt.Sprintf("arn:aws:sqs:%s:%s:%s", region, accountID, dlqName)

		props := fmt.Sprintf(`{"QueueUrl":%q,"QueueName":%q,"VisibilityTimeout":30}`, queueURL, q.name)
		pageResources = append(pageResources, Resource{Identifier: queueURL, Properties: props})
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  accountID,
			Region:     region,
			TypeName:   typeName,
			Identifier: queueURL,
			Properties: props,
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, queueURL)

		world.SQSQueues = append(world.SQSQueues,
			SQSQueueFixture{
				Region:            region,
				QueueURL:          queueURL,
				QueueARN:          queueARN,
				IsFIFO:            false,
				VisibilityTimeout: 30,
				Messages:          q.msgs,
			},
			// Paired DLQ (empty).
			SQSQueueFixture{
				Region:            region,
				QueueURL:          dlqURL,
				QueueARN:          dlqARN,
				IsFIFO:            false,
				VisibilityTimeout: 30,
				Messages:          nil,
			},
		)
	}

	// Make sqs reachable through the mock's allowed-service gate.
	found := false
	for _, svc := range world.AWSMock.AllowedServices {
		if svc == "sqs" {
			found = true
			break
		}
	}
	if !found {
		world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "sqs")
	}

	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoSQSAlias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoSQSSchema,
	})
	world.Oracle.Aliases[demoSQSAlias] = typeName
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
}

const demoCloudFormationStackSchema = `{
  "typeName": "AWS::CloudFormation::Stack",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/StackName"],
  "readOnlyProperties": ["/properties/StackId"],
  "properties": {
    "StackName": {"type": "string"},
    "StackId": {"type": "string"},
    "StackStatus": {"type": "string"},
    "Description": {"type": "string"}
  },
  "additionalProperties": false
}`

const demoCloudFormationStackAlias = "cloudformation-stacks"

// addDemoCloudFormationStackType appends a minimal stack type to demo worlds.
// The generic addStackEventFixtures helper later seeds deterministic
// DescribeStackEvents history for each row.
func addDemoCloudFormationStackType(world *World) {
	const typeName = "AWS::CloudFormation::Stack"
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID
	stacks := []string{"payments-api-dev", "ingest-pipeline-dev"}

	var pageResources []Resource
	for _, name := range stacks {
		stackID := "arn:aws:cloudformation:" + region + ":" + accountID + ":stack/" + name + "/mock-stack-id"
		props := mustJSON(map[string]any{
			"StackName":   name,
			"StackId":     stackID,
			"StackStatus": "CREATE_COMPLETE",
			"Description": "Demo stack for a1s stack event history.",
		})
		pageResources = append(pageResources, Resource{Identifier: name, Properties: props})
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  accountID,
			Region:     region,
			TypeName:   typeName,
			Identifier: name,
			Properties: props,
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, name)
	}

	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoCloudFormationStackAlias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoCloudFormationStackSchema,
	})
	world.Oracle.Aliases[demoCloudFormationStackAlias] = typeName
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
}

const demoEKSSchema = `{
  "typeName": "AWS::EKS::Cluster",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/Name"],
  "readOnlyProperties": ["/properties/Arn", "/properties/Endpoint"],
  "properties": {
    "Name": {"type": "string"},
    "Arn": {"type": "string"},
    "Endpoint": {"type": "string"},
    "Version": {"type": "string"},
    "Status": {"type": "string"},
    "RoleArn": {"type": "string"}
  },
  "additionalProperties": false
}`

const demoEKSAlias = "eks-clusters"

// addDemoEKSType appends a minimal EKS cluster type to demo worlds. The rows
// are browseable through CloudControl, and matching EKSClusterFixture entries
// back eks:DescribeCluster for the kubeconfig + k9s handoff.
func addDemoEKSType(world *World) {
	const typeName = "AWS::EKS::Cluster"
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID
	clusters := []string{"platform-dev", "payments-dev"}

	var pageResources []Resource
	for _, name := range clusters {
		arn := "arn:aws:eks:" + region + ":" + accountID + ":cluster/" + name
		endpoint := "https://" + deterministicSuffix(name+"|"+region) + ".gr7." + region + ".eks.amazonaws.com"
		props := mustJSON(map[string]any{
			"Name":     name,
			"Arn":      arn,
			"Endpoint": endpoint,
			"Version":  "1.32",
			"Status":   "ACTIVE",
			"RoleArn":  "arn:aws:iam::" + accountID + ":role/a1s-demo-eks",
		})
		pageResources = append(pageResources, Resource{Identifier: name, Properties: props})
		world.Details = append(world.Details, Detail{
			Scope:      scope,
			AccountID:  accountID,
			Region:     region,
			TypeName:   typeName,
			Identifier: name,
			Properties: props,
		})
		world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, name)
		world.EKSClusters = append(world.EKSClusters, EKSClusterFixture{
			Region:                   region,
			Name:                     name,
			ARN:                      arn,
			Endpoint:                 endpoint,
			CertificateAuthorityData: "bW9jay1kZW1vLWNh",
			Status:                   "ACTIVE",
			Version:                  "1.32",
		})
	}

	found := false
	for _, svc := range world.AWSMock.AllowedServices {
		if svc == "eks" {
			found = true
			break
		}
	}
	if !found {
		world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "eks")
	}
	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: demoEKSAlias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           demoEKSSchema,
	})
	world.Oracle.Aliases[demoEKSAlias] = typeName
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: pageResources,
	})
}

// SchemalessTypeName is the synthetic registry type ProvisioningVariants
// appends: DescribeType knows it but returns no Schema document, the shape
// some real registry types publish.
const SchemalessTypeName = "AWS::Mock::Schemaless"

// applyProvisioningVariants relabels the generated fixtures with the
// non-default CloudFormation provisioning behaviors — the second type becomes
// IMMUTABLE (replaced on update), the third NON_PROVISIONABLE (no
// CloudControl writes) — and appends the schema-less type. The labels are the
// generated cloudformation/types ProvisioningType enum strings, wired through
// SchemaFixture.ProvisioningType for the mock's ListTypes/DescribeType.
func applyProvisioningVariants(world *World) {
	if len(world.Schemas) > 1 {
		world.Schemas[1].ProvisioningType = string(cftypes.ProvisioningTypeImmutable)
	}
	if len(world.Schemas) > 2 {
		world.Schemas[2].ProvisioningType = string(cftypes.ProvisioningTypeNonProvisionable)
	}
	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: SchemalessTypeName, Alias: "schemaless"})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         SchemalessTypeName,
		ProvisioningType: string(cftypes.ProvisioningTypeFullyMutable),
	})
	world.Oracle.Aliases["schemaless"] = SchemalessTypeName
}

// rollSwarmFeatures draws each feature independently at ~50% (the swarm
// testing default) unless an explicit vector pins it, then normalizes the
// hard constraints: EmptyFinalPage implies Paginate, and PermanentError
// needs a second browsable surface (MultiRegion or ManyTypes) so the active
// type always stays listable in the first region.
func rollSwarmFeatures(rng *rand.Rand, explicit *SwarmFeatures) SwarmFeatures {
	var f SwarmFeatures
	if explicit != nil {
		f = *explicit
	} else {
		f = SwarmFeatures{
			Paginate:        rng.Intn(2) == 0,
			EmptyFinalPage:  rng.Intn(2) == 0,
			TransientErrors: rng.Intn(2) == 0,
			PermanentError:  rng.Intn(2) == 0,
			MultiRegion:     rng.Intn(2) == 0,
			ManyTypes:       rng.Intn(2) == 0,
			ManyRows:        rng.Intn(2) == 0,
		}
	}
	if f.EmptyFinalPage {
		f.Paginate = true
	}
	if f.PermanentError && !f.MultiRegion && !f.ManyTypes {
		f.PermanentError = false
	}
	return f
}

// swarmPermanentErrorVictim picks the one (region, type) listing the
// PermanentError feature denies: the second region's first type when
// multi-region (mirroring ProfileGroupErrors), else the last of several
// types — never the active type in the first region, which the oracle and
// the normalization in rollSwarmFeatures keep browsable.
func swarmPermanentErrorVictim(features *SwarmFeatures, regions []string, selected []CorpusType, region string, typeIdx int) bool {
	if features == nil || !features.PermanentError {
		return false
	}
	if features.MultiRegion {
		return len(regions) > 1 && region == regions[1] && typeIdx == 0
	}
	return typeIdx == len(selected)-1
}

// listPagesFor emits a type's listing: the single complete page every
// curated profile uses, or — with the swarm Paginate feature — token-chained
// pages of two rows (matching the scenario fetch PageSize so the app
// genuinely pages), optionally terminated by an empty final page.
func listPagesFor(scope, accountID, region, typeName string, rows []Resource, features *SwarmFeatures) []ListPage {
	if features == nil || !features.Paginate {
		return []ListPage{{
			Scope:     scope,
			AccountID: accountID,
			Region:    region,
			TypeName:  typeName,
			PageToken: "",
			Resources: rows,
		}}
	}
	const pageSize = 2
	chunks := make([][]Resource, 0, len(rows)/pageSize+2)
	for start := 0; start < len(rows); start += pageSize {
		end := min(start+pageSize, len(rows))
		chunks = append(chunks, rows[start:end])
	}
	if len(chunks) == 0 {
		chunks = append(chunks, nil)
	}
	if features.EmptyFinalPage {
		chunks = append(chunks, nil)
	}
	pages := make([]ListPage, 0, len(chunks))
	for i, chunk := range chunks {
		token := ""
		if i > 0 {
			token = fmt.Sprintf("page-%d", i)
		}
		next := ""
		if i < len(chunks)-1 {
			next = fmt.Sprintf("page-%d", i+1)
		}
		pages = append(pages, ListPage{
			Scope:         scope,
			AccountID:     accountID,
			Region:        region,
			TypeName:      typeName,
			PageToken:     token,
			NextPageToken: next,
			Resources:     chunk,
		})
	}
	return pages
}

func Materialize(dir string, world World) error {
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "aws"), 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "scenario.json"), world); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "oracle.json"), world.Oracle); err != nil {
		return err
	}
	files := map[string]string{
		filepath.Join(dir, "config", "config.yaml"):      world.Config.ConfigYAML,
		filepath.Join(dir, "config", "credentials.yaml"): world.Config.CredentialsYAML,
		filepath.Join(dir, "aws", "config"):              world.Config.AWSConfig,
		filepath.Join(dir, "aws", "credentials"):         world.Config.AWSCredentials,
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

func knownProfile(profile string) bool {
	for _, candidate := range Profiles {
		if candidate == profile {
			return true
		}
	}
	return false
}

func typeCountForProfile(profile string) int {
	switch profile {
	case ProfilePromptAliases:
		return 3
	default:
		return 1
	}
}

func rowsForProfile(profile string) int {
	switch profile {
	case ProfileDetailHeavy, ProfileExportPrefetch:
		return 5
	case ProfileDemo:
		return 8
	default:
		return 3
	}
}

// relationPairTypes returns the first (corpus-order, hence deterministic)
// pair of corpus types where the embedded reference catalog marks a TOP-LEVEL
// source property as either a jumpable reference to the target's primary
// identifier or, when secondary is true, a non-jumpable secondary-key
// reference with a pinned targetPath. Top-level keeps the seeding a single
// property write.
func relationPairTypes(corpus []CorpusType, secondary bool) (source, target CorpusType, pairRef refs.Ref, err error) {
	byName := make(map[string]CorpusType, len(corpus))
	for _, doc := range corpus {
		byName[doc.TypeName] = doc
	}
	for _, doc := range corpus {
		for _, ref := range refs.ForType(doc.TypeName) {
			if secondary {
				if ref.Jumpable || ref.TargetPath == "" {
					continue
				}
			} else if !ref.Jumpable {
				continue
			}
			name := strings.TrimPrefix(ref.Path, "/properties/")
			if strings.Contains(name, "/") {
				continue
			}
			if _, ok := doc.Properties[name]; !ok {
				continue
			}
			tgt, ok := byName[ref.Target]
			if !ok || tgt.TypeName == doc.TypeName {
				continue
			}
			return doc, tgt, ref, nil
		}
	}
	kind := "jumpable"
	if secondary {
		kind = "secondary-key"
	}
	return CorpusType{}, CorpusType{}, refs.Ref{}, fmt.Errorf("no %s relation pair found in corpus", kind)
}

// seedRelation overwrites every source detail's reference property with a
// value resolving to the first generated target in the same scope (region rows
// must reference same-region targets). Jumpable refs use the target identifier;
// secondary-key refs use the targetPath value from the target detail so the
// related overlay has to list-scan the target type to find the identifier. For
// a reference carrying an ARN derivation recipe the seeded value is a mock ARN
// EMBEDDING the identifier as its final resource segment, so extraction derives
// back exactly the target identifier.
func seedRelation(world *World, source, target CorpusType, pairRef refs.Ref) {
	prop := strings.TrimPrefix(pairRef.Path, "/properties/")
	byScope := map[string]string{}
	valueByScope := map[string]string{}
	targetValues := map[string]map[string]string{}
	for _, d := range world.Details {
		if d.TypeName == target.TypeName {
			value := relationReferenceValue(d, pairRef)
			if targetValues[d.Scope] == nil {
				targetValues[d.Scope] = map[string]string{}
			}
			targetValues[d.Scope][d.Identifier] = value
			if _, ok := byScope[d.Scope]; !ok || !pairRef.Jumpable {
				byScope[d.Scope] = d.Identifier
				valueByScope[d.Scope] = value
			}
		}
	}
	if field := relationTargetField(pairRef); field != "" {
		seedRelationListTargetField(world, target.TypeName, field, targetValues)
	}
	for i := range world.Details {
		d := &world.Details[i]
		if d.TypeName != source.TypeName || byScope[d.Scope] == "" {
			continue
		}
		var props map[string]any
		if json.Unmarshal([]byte(d.Properties), &props) != nil {
			continue
		}
		value := valueByScope[d.Scope]
		if value == "" {
			value = byScope[d.Scope]
		}
		if pairRef.Jumpable && pairRef.Derive != "" {
			value = fmt.Sprintf("arn:aws:mock:%s:111111111111:%s/%s",
				d.Region, shortTypeName(target.TypeName), value)
		}
		props[prop] = value
		d.Properties = mustJSON(props)
	}
	world.Relation = &RelationSeed{
		SourceType:              source.TypeName,
		Property:                prop,
		Path:                    "/properties/" + prop,
		TargetType:              target.TypeName,
		TargetIdentifierByScope: byScope,
	}
}

func seedRelationListTargetField(world *World, targetType, field string, values map[string]map[string]string) {
	for i := range world.ListResources {
		page := &world.ListResources[i]
		if page.TypeName != targetType {
			continue
		}
		for j := range page.Resources {
			row := &page.Resources[j]
			value := values[page.Scope][row.Identifier]
			if value == "" {
				continue
			}
			var props map[string]any
			if json.Unmarshal([]byte(row.Properties), &props) != nil {
				continue
			}
			props[field] = value
			row.Properties = mustJSON(props)
		}
	}
}

func relationReferenceValue(d Detail, pairRef refs.Ref) string {
	if pairRef.Jumpable || pairRef.TargetPath == "" {
		return d.Identifier
	}
	field := relationTargetField(pairRef)
	if field == "" {
		return d.Identifier
	}
	var props map[string]any
	if json.Unmarshal([]byte(d.Properties), &props) != nil {
		return d.Identifier
	}
	if value, ok := props[field].(string); ok && value != "" {
		return value
	}
	return d.Identifier
}

func relationTargetField(pairRef refs.Ref) string {
	if pairRef.Jumpable || pairRef.TargetPath == "" {
		return ""
	}
	field := strings.TrimPrefix(pairRef.TargetPath, "/properties/")
	if strings.Contains(field, "/") {
		return ""
	}
	return field
}

func pickTypes(corpus []CorpusType, rng *rand.Rand, profile string, count int) []CorpusType {
	if profile == ProfileDemo {
		return demoTypes(corpus, count)
	}
	filtered := make([]CorpusType, 0, len(corpus))
	for _, doc := range corpus {
		if profile == ProfileColumnsSchema && len(doc.Properties) < 6 {
			continue
		}
		filtered = append(filtered, doc)
	}
	if len(filtered) == 0 {
		filtered = corpus
	}
	perm := rng.Perm(len(filtered))
	out := make([]CorpusType, 0, count)
	seen := map[string]bool{}
	for _, idx := range perm {
		doc := filtered[idx]
		if seen[doc.TypeName] {
			continue
		}
		out = append(out, doc)
		seen[doc.TypeName] = true
		if len(out) >= count {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TypeName < out[j].TypeName })
	return out
}

// demoPreferredTypes is the photogenic shortlist, in preference order.
// AWS::S3::Bucket leads, but it currently fails safeForBombadil (121KB
// schema, 30 properties, 84 $refs); the preference stays so it activates
// automatically if the published schema ever slims down. The rest are
// instantly recognizable services whose schemas DO pass the corpus filter.
var demoPreferredTypes = []string{
	"AWS::S3::Bucket",
	"AWS::Logs::LogGroup",
	"AWS::ECR::Repository",
	"AWS::DynamoDB::Table",
	"AWS::ECS::Cluster",
	"AWS::SQS::Queue",
}

// demoTypes picks demo-world types deterministically — never from the rng —
// so every demo recording shows the same world regardless of seed-dependent
// draws elsewhere: first preferred shortlist hits, then the friendliness
// rank over whatever the corpus offers.
func demoTypes(corpus []CorpusType, count int) []CorpusType {
	byName := map[string]CorpusType{}
	for _, doc := range corpus {
		byName[doc.TypeName] = doc
	}
	out := make([]CorpusType, 0, count)
	seen := map[string]bool{}
	for _, name := range demoPreferredTypes {
		doc, ok := byName[name]
		if !ok || seen[name] {
			continue
		}
		out = append(out, doc)
		seen[name] = true
		if len(out) >= count {
			return out
		}
	}
	ranked := append([]CorpusType(nil), corpus...)
	sort.SliceStable(ranked, func(i, j int) bool {
		ri, rj := demoTypeRank(ranked[i]), demoTypeRank(ranked[j])
		if ri != rj {
			return ri < rj
		}
		return ranked[i].TypeName < ranked[j].TypeName
	})
	for _, doc := range ranked {
		if seen[doc.TypeName] {
			continue
		}
		out = append(out, doc)
		seen[doc.TypeName] = true
		if len(out) >= count {
			break
		}
	}
	return out
}

// demoTypeRank scores a type's GIF-friendliness (lower is better): a
// "…Name" primary identifier renders the friendly demo identifiers
// naturally (Arn/Url/Id identifiers read as machine noise), and a property
// count near eight fills the table and detail views without overwhelming
// them.
func demoTypeRank(doc CorpusType) int {
	rank := 0
	if !strings.HasSuffix(primaryIdentifierName(doc), "Name") {
		rank += 100
	}
	delta := len(doc.Properties) - 8
	if delta < 0 {
		delta = -delta
	}
	return rank + delta
}

// demoIdentifierWords feed demo resource names: an environment-ish prefix
// paired with an asset-ish suffix (prod-assets, staging-logs, …) so README
// recordings read like real infrastructure. Pairing is by seeded
// permutation — deterministic from the world seed, never random hex.
var (
	demoEnvWords = []string{
		"prod", "staging", "dev", "media", "internal", "archive",
		"shared", "analytics", "billing", "backup", "edge", "platform",
	}
	demoAssetWords = []string{
		"assets", "logs", "uploads", "reports", "metrics", "snapshots",
		"cache", "events", "exports", "audit", "images", "queue",
	}
)

func demoIdentifiers(rng *rand.Rand, n int) []string {
	envs := rng.Perm(len(demoEnvWords))
	assets := rng.Perm(len(demoAssetWords))
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		name := demoEnvWords[envs[i%len(envs)]] + "-" + demoAssetWords[assets[i%len(assets)]]
		// Past one full cycle the env/asset pairing repeats exactly; a
		// numeric suffix keeps oversized demo worlds collision-free.
		if i >= len(demoEnvWords) {
			name = fmt.Sprintf("%s-%02d", name, i+1)
		}
		out = append(out, name)
	}
	return out
}

func generatedResources(doc CorpusType, rng *rand.Rand, scope, region string, n int, profile string) ([]Resource, []Resource) {
	listRows := make([]Resource, 0, n)
	details := make([]Resource, 0, n)
	idName := primaryIdentifierName(doc)
	columns := preferredColumns(doc, 3)
	var demoNames []string
	if profile == ProfileDemo {
		demoNames = demoIdentifiers(rng, n)
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("%s-%s-%02d", shortTypeName(doc.TypeName), strings.ReplaceAll(region, "-", ""), i+1)
		if demoNames != nil {
			id = demoNames[i]
		}
		full := generatedProperties(doc, rng, idName, id, region, true)
		sparse := map[string]any{idName: id}
		for _, col := range columns {
			if value, ok := full[col]; ok {
				sparse[col] = value
			}
		}
		listRows = append(listRows, Resource{Identifier: id, Properties: mustJSON(sparse)})
		details = append(details, Resource{Identifier: id, Properties: mustJSON(full)})
	}
	return listRows, details
}

func generatedProperties(doc CorpusType, rng *rand.Rand, idName, id, region string, full bool) map[string]any {
	out := map[string]any{idName: id}
	names := make([]string, 0, len(doc.Properties))
	for name := range doc.Properties {
		if name != idName {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	limit := len(names)
	if !full && limit > 3 {
		limit = 3
	}
	for i, name := range names {
		if !full && i >= limit {
			break
		}
		out[name] = valueForProperty(doc, name, rng, id, region, 0)
	}
	return out
}

func valueForProperty(doc CorpusType, name string, rng *rand.Rand, id, region string, depth int) any {
	prop, _ := doc.Properties[name].(map[string]any)
	if strings.Contains(strings.ToLower(name), "arn") {
		return fmt.Sprintf("arn:aws:mock:%s:111111111111:%s/%s", region, strings.ToLower(shortTypeName(doc.TypeName)), id)
	}
	if strings.EqualFold(name, "Region") {
		return region
	}
	if enum, ok := prop["enum"].([]any); ok && len(enum) > 0 {
		return enum[rng.Intn(len(enum))]
	}
	switch schemaType(prop) {
	case "integer":
		return rng.Intn(100)
	case "number":
		return float64(rng.Intn(1000)) / 10
	case "boolean":
		return rng.Intn(2) == 0
	case "array":
		if strings.EqualFold(name, "Tags") {
			// Two deterministic tags so tag columns (tag:Name, tag:Env) have
			// demonstrable values in generated/demo worlds. Env derives from
			// the id (not the rng) so adding it never shifts other draws.
			env := []string{"prod", "staging", "dev"}[len(id)%3]
			return []map[string]string{{"Key": "Name", "Value": id}, {"Key": "Env", "Value": env}}
		}
		return []any{fmt.Sprintf("%s-item", strings.ToLower(name))}
	case "object":
		if depth > 0 {
			return map[string]any{"Value": fmt.Sprintf("%s-value", name)}
		}
		return map[string]any{"Name": fmt.Sprintf("%s-%s", strings.ToLower(name), id)}
	default:
		return fmt.Sprintf("%s-%s", strings.ToLower(name), id)
	}
}

func schemaType(prop map[string]any) string {
	if prop == nil {
		return "string"
	}
	switch t := prop["type"].(type) {
	case string:
		return t
	case []any:
		for _, v := range t {
			if s, ok := v.(string); ok && s != "null" {
				return s
			}
		}
	}
	if _, ok := prop["properties"]; ok {
		return "object"
	}
	if _, ok := prop["items"]; ok {
		return "array"
	}
	return "string"
}

func preferredColumns(doc CorpusType, max int) []string {
	names := make([]string, 0, len(doc.Properties))
	idName := primaryIdentifierName(doc)
	names = append(names, idName)
	for name := range doc.Properties {
		// Arn is no longer a default column in the app, so generated worlds
		// keep arn-flavored properties out of the preferred selection too;
		// they stay available through the column picker. The primary
		// identifier is exempt — it always leads the selection.
		if name == idName || strings.Contains(strings.ToLower(name), "arn") {
			continue
		}
		names = append(names, name)
	}
	tail := names[1:]
	sort.SliceStable(tail, func(i, j int) bool {
		a := tail[i]
		b := tail[j]
		return columnRank(a) < columnRank(b) || (columnRank(a) == columnRank(b) && a < b)
	})
	if len(names) > max {
		names = names[:max]
	}
	return names
}

func columnRank(name string) int {
	l := strings.ToLower(name)
	switch {
	case strings.Contains(l, "state"), strings.Contains(l, "status"):
		return 0
	case strings.Contains(l, "name"):
		return 1
	default:
		return 2
	}
}

func buildConfig(world World) ConfigFiles {
	credentialID := config.CredentialID("mock-sdk")
	cfg := config.DefaultConfig()
	cfg.Credentials = []config.Credential{{
		ID:       credentialID,
		Alias:    "mock",
		Provider: config.CredentialProviderSDKProfile,
		SDKProfile: &config.SDKProfileCredentialProvider{
			Profile: "a1s-mock",
		},
	}}
	if world.DemoStory == DemoStoryIngest {
		cfg.RegionScopes = []config.RegionScope{
			{
				ID:           "dev-ro",
				Alias:        "dev-ro",
				CredentialID: credentialID,
				Region:       world.Regions[0],
				Accent:       "blue",
			},
			{
				ID:           "dev-admin",
				Alias:        "dev-admin",
				CredentialID: credentialID,
				Region:       world.Regions[0],
				Accent:       "red",
			},
		}
		cfg.ScopeAliasReservations = []config.ScopeAliasReservation{
			{Alias: "dev-ro", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "dev-ro"},
			{Alias: "dev-admin", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "dev-admin"},
		}
		cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindRegion, ID: "dev-ro", ResourceType: world.ResourceTypes[0].TypeName}
	} else {
		for _, region := range world.Regions {
			id := config.RegionScopeID(scopeID(region))
			alias := scopeID(region)
			cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
				ID:           id,
				Alias:        alias,
				CredentialID: credentialID,
				Region:       region,
			})
			cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
				Alias:     alias,
				OwnerKind: config.AliasOwnerRegionScope,
				OwnerID:   string(id),
			})
		}
		if len(world.Regions) > 1 {
			cfg.GroupScopes = []config.GroupScope{{
				ID:             "mock-group",
				Alias:          "mock-group",
				RegionScopeIDs: []config.RegionScopeID{"mock-us-east-1", "mock-us-west-2"},
			}}
			cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
				Alias:     "mock-group",
				OwnerKind: config.AliasOwnerGroupScope,
				OwnerID:   "mock-group",
			})
			cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindGroup, ID: "mock-group", ResourceType: world.ResourceTypes[0].TypeName}
		} else {
			cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindRegion, ID: scopeID(world.Regions[0]), ResourceType: world.ResourceTypes[0].TypeName}
		}
	}
	cfg.ResourceTypeAliases = map[string]string{}
	for _, rt := range world.ResourceTypes {
		if rt.Alias != "" {
			cfg.ResourceTypeAliases[rt.Alias] = rt.TypeName
		}
	}
	for alias, typeName := range world.Oracle.Aliases {
		cfg.ResourceTypeAliases[alias] = typeName
	}
	cfg.Views = map[string]config.View{world.ResourceTypes[0].TypeName: {Columns: append([]string(nil), world.Oracle.ExpectedColumns...)}}
	cfg.Fetch.PageSize = 2
	cfg.Fetch.PrefetchPages = 0
	cfg.Fetch.PrefetchAhead = 2
	cfg.Fetch.DetailFetchers = 1
	cfg.Fetch.Burst = 1
	cfg.Fetch.RatePerSecond = 20
	configYAML, _ := yaml.Marshal(cfg)
	return ConfigFiles{
		ConfigYAML:      string(configYAML),
		CredentialsYAML: "{}\n",
		AWSConfig:       "[profile a1s-mock]\nregion = us-east-1\noutput = json\n",
		AWSCredentials:  "[a1s-mock]\naws_access_key_id = A1SMOCKACCESSKEY\naws_secret_access_key = A1SMOCKSECRETKEY\naws_session_token = A1SMOCKSESSION\n",
	}
}

func topKeys(raw string) []string {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func mustJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func aliasForType(typeName string) string {
	parts := strings.Split(typeName, "::")
	if len(parts) >= 3 {
		return strings.ToLower(parts[1] + "-" + parts[2])
	}
	return "type0"
}

func shortTypeName(typeName string) string {
	parts := strings.Split(typeName, "::")
	if len(parts) == 0 {
		return "resource"
	}
	return strings.ToLower(parts[len(parts)-1])
}

func scopeID(region string) string {
	return "mock-" + region
}

// addDemoSecretsFixture seeds a Secrets Manager fixture with a FAKE value
// so demo and list worlds can exercise the value-reveal flow.
//
// SECURITY: the Value field is always FAKE ("REDACTED-DEMO"). Never seed a
// real credential here.
func addDemoSecretsFixture(world *World) {
	if len(world.Regions) == 0 {
		return
	}
	region := world.Regions[0]
	world.SecretsManager = append(world.SecretsManager, SecretsManagerFixture{
		Region:    region,
		SecretID:  "demo/app-credentials",
		VersionID: "v-demo-1",
		// FAKE value — not a real credential. This is safe to commit.
		Value: `{"username":"demo","password":"REDACTED-DEMO"}`,
	})
	// Ensure secretsmanager is in the allowed services list.
	found := false
	for _, s := range world.AWSMock.AllowedServices {
		if s == "secretsmanager" {
			found = true
			break
		}
	}
	if !found {
		world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "secretsmanager")
	}
}

// --- SNS (service wave: extras) ---

// addDemoSNSTopics seeds SNS topic fixtures for any AWS::SNS::Topic rows in
// the world. Topics get a DisplayName and a small SubscriptionsConfirmed count
// so sns:GetTopicAttributes returns something meaningful and the publish modal
// shows a real subscriber count in its confirm step.
func addDemoSNSTopics(world *World) {
	const typeName = "AWS::SNS::Topic"
	if len(world.Regions) == 0 || len(world.Accounts) == 0 {
		return
	}
	region := world.Regions[0]
	account := world.Accounts[0].ID
	scope := scopeID(region)

	var topicARNs []string
	for _, page := range world.ListResources {
		if page.TypeName != typeName || page.Scope != scope {
			continue
		}
		for _, r := range page.Resources {
			topicARNs = append(topicARNs, r.Identifier)
		}
	}
	if len(topicARNs) == 0 {
		// AWS::SNS::Topic was not selected for this world's corpus; nothing to seed.
		return
	}

	for i, arn := range topicARNs {
		// Derive a topic name from the ARN if possible; fall back to a minted name.
		topicName := snsTopicNameFromARN(arn)
		if topicName == "" {
			topicName = fmt.Sprintf("demo-topic-%02d", i+1)
			arn = fmt.Sprintf("arn:aws:sns:%s:%s:%s", region, account, topicName)
		}
		world.SNSTopics = append(world.SNSTopics, SNSTopicFixture{
			Region:                 region,
			TopicARN:               arn,
			DisplayName:            topicName,
			SubscriptionsConfirmed: (i % 5) + 1, // 1–5 subscribers, varies per topic
		})
	}
}

// snsTopicNameFromARN extracts the topic name from an SNS ARN. SNS ARNs use
// the form arn:aws:sns:<region>:<account>:<name>. Returns "" if the ARN does
// not match.
func snsTopicNameFromARN(arn string) string {
	// arn:aws:sns:<region>:<account>:<name>
	parts := strings.SplitN(arn, ":", 6)
	if len(parts) == 6 {
		return parts[5]
	}
	return ""
}

// --- end SNS ---
