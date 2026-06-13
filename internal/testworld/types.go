// Package testworld builds deterministic AWS-like worlds for hermetic SDK and
// terminal tests. It is test infrastructure: generated worlds are intentionally
// small, realistic enough to exercise a1s behavior, and biased toward resources
// whose CloudFormation schemas are easy for terminal tests to handle.
package testworld

import "encoding/json"

const (
	ProfileListBasic      = "list-basic"
	ProfileDetailHeavy    = "detail-heavy"
	ProfileColumnsSchema  = "columns-schema"
	ProfileGroupErrors    = "group-errors"
	ProfilePromptAliases  = "prompt-aliases"
	ProfileResizeOverlay  = "resize-overlay"
	ProfileExportPrefetch = "export-prefetch"
	ProfileMutationCancel = "mutation-cancel"
	// ProfileDemo builds a photogenic single-region world for VHS/README
	// recordings: one recognizable resource type picked deterministically
	// (never by seed) and friendly identifiers (prod-assets, staging-logs, …)
	// instead of the synthetic type-region-NN names — demo GIFs should read
	// like real infrastructure, not like a fuzzer corpus.
	ProfileDemo = "demo"
	// ProfileSwarm composes the world from independent seeded coin flips over
	// SwarmFeatures instead of a curated bundle — swarm testing proper (Groce
	// et al., ISSTA 2012): random feature OMISSION matters because an
	// always-on feature can suppress bugs in everything else. The drawn
	// vector is recorded on World.Features so runs can be mined later for
	// trigger/suppressor correlations.
	ProfileSwarm = "swarm"
)

const (
	// DemoStoryIngest builds the README hero incident world: an S3 ingest
	// pipeline with a Lambda processor, an alarm, a missing IAM permission,
	// and a mock-side story transition that produces the processed object
	// after the policy is fixed and the function is invoked.
	DemoStoryIngest = "ingest"
)

var Profiles = []string{
	ProfileListBasic,
	ProfileDetailHeavy,
	ProfileColumnsSchema,
	ProfileGroupErrors,
	ProfilePromptAliases,
	ProfileResizeOverlay,
	ProfileExportPrefetch,
	ProfileMutationCancel,
	ProfileDemo,
	ProfileSwarm,
}

// SwarmFeatures is one swarm world's feature vector. Each field is drawn
// independently (~50%) from the scenario seed unless supplied explicitly;
// hard constraints are normalized afterwards (EmptyFinalPage implies
// Paginate; PermanentError requires a second browsable surface).
type SwarmFeatures struct {
	// Paginate splits each type's listing into token-chained pages of two
	// rows (matching the scenario fetch PageSize) so the app genuinely pages.
	Paginate bool `json:"paginate"`
	// EmptyFinalPage terminates pagination with a zero-resource page that
	// still carried a NextToken on its predecessor.
	EmptyFinalPage bool `json:"emptyFinalPage"`
	// TransientErrors throttles the FIRST ListResources and GetResource call
	// for the active type (the SDK retryer should recover transparently).
	TransientErrors bool `json:"transientErrors"`
	// PermanentError denies one non-active listing surface outright.
	PermanentError bool `json:"permanentError"`
	// MultiRegion adds a second region and a group scope over both.
	MultiRegion bool `json:"multiRegion"`
	// ManyTypes selects three resource types instead of one.
	ManyTypes bool `json:"manyTypes"`
	// ManyRows generates twelve rows per type instead of three.
	ManyRows bool `json:"manyRows"`
}

type CorpusType struct {
	TypeName             string          `json:"typeName"`
	Schema               json.RawMessage `json:"schema"`
	ProvisioningType     string          `json:"provisioningType"`
	PrimaryIdentifier    []string        `json:"primaryIdentifier,omitempty"`
	ReadOnlyProperties   []string        `json:"readOnlyProperties,omitempty"`
	CreateOnlyProperties []string        `json:"createOnlyProperties,omitempty"`
	Properties           map[string]any  `json:"properties,omitempty"`
	Definitions          map[string]any  `json:"definitions,omitempty"`
	Handlers             map[string]any  `json:"handlers,omitempty"`
	SourceFile           string          `json:"sourceFile,omitempty"`
}

type World struct {
	Seed         int64  `json:"seed"`
	SwarmProfile string `json:"swarmProfile"`
	// Features is the drawn feature vector for ProfileSwarm worlds (nil for
	// curated profiles) — the run's identity for trigger/suppressor mining.
	Features      *SwarmFeatures  `json:"swarmFeatures,omitempty"`
	DemoStory     string          `json:"demoStory,omitempty"`
	Accounts      []Account       `json:"accounts"`
	Regions       []string        `json:"regions"`
	ResourceTypes []ResourceType  `json:"resourceTypes"`
	Schemas       []SchemaFixture `json:"schemas"`
	ListResources []ListPage      `json:"listResources"`
	Details       []Detail        `json:"details"`
	// LogEvents and TrailEvents back the event-stream surfaces: CloudWatch
	// Logs FilterLogEvents and CloudTrail LookupEvents. Timestamps are epoch
	// millis / seconds stamped relative to generation time so window-bounded
	// queries issued shortly after generation observe them.
	LogEvents   []LogEventFixture   `json:"logEvents,omitempty"`
	TrailEvents []TrailEventFixture `json:"trailEvents,omitempty"`
	// SSMInstances back ssm:DescribeInstanceInformation and gate
	// ssm:StartSession: only listed instances are SSM-managed. The session
	// websocket protocol is NOT modeled — StartSession mints a deterministic
	// payload and the plugin handoff is live-tier/manual.
	SSMInstances []SSMInstanceFixture `json:"ssmInstances,omitempty"`
	// LambdaFunctions back lambda:Invoke. The mock echoes the request payload
	// as the response. FunctionError shapes the X-Amz-Function-Error header.
	// Invoke is synchronous-by-design; there is no polling or WatchEventsMsg
	// handoff (see docs/ARCHITECTURE.md "Mutations are asynchronous").
	LambdaFunctions []LambdaFunctionFixture `json:"lambdaFunctions,omitempty"`
	// KinesisShards back kinesis:ListShards and gate kinesis:GetShardIterator.
	// KinesisRecords back kinesis:GetRecords with deterministic ordering.
	KinesisShards  []KinesisShardFixture  `json:"kinesisShards,omitempty"`
	KinesisRecords []KinesisRecordFixture `json:"kinesisRecords,omitempty"`
	Errors         []MockError            `json:"errors,omitempty"`
	// DynamoTables back DynamoDB operations: DescribeTable, Query, Scan,
	// PutItem, DeleteItem, GetItem. Each table fixture carries its key schema,
	// GSIs, and items. The mock models single-table operations; transactions and
	// batch operations are not modeled. Mutations (PutItem, DeleteItem) rewrite
	// the item set copy-on-write under mu.
	DynamoTables []DynamoTableFixture `json:"dynamoTables,omitempty"`
	// SQSQueues backs the SQS operations: GetQueueAttributes, ReceiveMessage,
	// DeleteMessage, SendMessage, StartMessageMoveTask. Each queue carries a
	// seeded message list; ReceiveMessage returns up to maxMessages from the
	// head of that list. The mock models visibility via a deleted-message set
	// (DeleteMessage = permanent remove) but does NOT model actual timeout
	// reappearance (live-tier-only per the design). ReceiveCount is tracked
	// in-memory and increments on each ReceiveMessage call, mirroring the real
	// SQS side-effect documented in the surface UI.
	SQSQueues []SQSQueueFixture `json:"sqsQueues,omitempty"`
	// SFNStateMachines and SFNExecutions back the Step Functions operations:
	// ListExecutions, DescribeExecution, StartExecution.
	// Each state machine fixture carries an ARN, name, and optional definition.
	// Each execution fixture carries status, input/output/error and start/stop timestamps.
	SFNStateMachines []SFNStateMachineFixture `json:"sfnStateMachines,omitempty"`
	SFNExecutions    []SFNExecutionFixture    `json:"sfnExecutions,omitempty"`
	// SNSTopics back the SNS operations: Publish and GetTopicAttributes.
	// Each topic carries its ARN, optional DisplayName, and SubscriptionsConfirmed
	// count. The mock echoes a deterministic MessageId for Publish; FIFO topics
	// are detected by the ARN suffix ".fifo".
	SNSTopics []SNSTopicFixture `json:"snsTopics,omitempty"`
	// S3Buckets back the svc/s3 object browser: ListObjectsV2 (prefix/delimiter),
	// HeadObject, GetObject, PutObject, DeleteObjects, and the multipart family.
	// Each bucket carries seeded objects (key/body/content-type) so a prefix
	// listing yields CommonPrefixes folders + objects. Presigning is client-side
	// (no request reaches the mock).
	S3Buckets []S3BucketFixture `json:"s3Buckets,omitempty"`
	// SecretsManager backs the svc/secrets value-viewer: GetSecretValue and
	// DescribeSecret. Each fixture carries a FAKE value (never a real secret).
	// The mock round-trip in mock_secrets_test.go validates Smithy wire fidelity.
	SecretsManager []SecretsManagerFixture `json:"secretsManager,omitempty"`
	// ECSTaskFixtures back the ECS exec surface: ListTasks, DescribeTasks,
	// ExecuteCommand. Each task carries its ARN, cluster, service name,
	// containers, and enableExecuteCommand state. ExecuteCommand mints a
	// deterministic session payload per (cluster, task, container); the
	// websocket data channel is NOT modeled (live-tier-only per the design).
	ECSTaskFixtures []ECSTaskFixture `json:"ecsTaskFixtures,omitempty"`
	// --- Stream sources wave: alarms + stack events ---
	// Alarms back the CloudWatch alarm operations: DescribeAlarms
	// (StateValue-filtered, the ALARM-count badge) and DescribeAlarmHistory
	// (StateUpdate items, the :alarms stream source). Seeded only for worlds
	// generated with GenerateOptions.Alarms so existing harness frames keep
	// a quiet badge.
	Alarms []AlarmFixture `json:"alarms,omitempty"`
	// StackEvents back cloudformation:DescribeStackEvents for any
	// AWS::CloudFormation::Stack rows the world carries (self-guarding:
	// no stack rows, no fixtures).
	StackEvents []StackEventFixture `json:"stackEvents,omitempty"`
	// --- end stream sources wave ---
	// EKSClusters back the EKS kubeconfig + k9s handoff surface:
	// eks:DescribeCluster only. Each cluster carries the connection material
	// a kubeconfig embeds (endpoint, base64 CA data, status). The Kubernetes
	// API channel and the k9s handoff are NOT modeled — the handoff is the
	// untestable-headless boundary, exercised against a fake k9s binary.
	EKSClusters []EKSClusterFixture `json:"eksClusters,omitempty"`
	// SSOPageSize, when positive, splits the SSO portal listings
	// (ListAccounts, ListAccountRoles) into nextToken-chained pages of at
	// most this many entries; zero serves complete listings.
	SSOPageSize int `json:"ssoPageSize,omitempty"`
	// Mutation shapes CloudControl mutation status polling; nil keeps the
	// default immediate-SUCCESS behavior.
	Mutation *MutationShaping `json:"mutationShaping,omitempty"`
	// Relation records the seeded related-resource pair when the world was
	// generated with GenerateOptions.RelationPair (nil otherwise).
	Relation *RelationSeed `json:"relation,omitempty"`
	Config   ConfigFiles   `json:"config"`
	AWSMock  AWSMock       `json:"awsMock"`
	Oracle   Oracle        `json:"oracle"`
}

// RelationSeed describes the related-resource pair a RelationPair world
// carries: every SourceType detail's Property holds an existing TargetType
// identifier from the same scope, and the embedded reference catalog
// (internal/refs) marks Path as a jumpable reference to TargetType — so the
// o -> related-table -> enter -> peek flow resolves end to end against the
// mock.
type RelationSeed struct {
	SourceType string `json:"sourceType"`
	// Property is the top-level source detail property carrying the value.
	Property string `json:"property"`
	// Path is the catalog path ("/properties/" + Property).
	Path       string `json:"path"`
	TargetType string `json:"targetType"`
	// TargetIdentifierByScope maps scope id -> the seeded target identifier
	// (the first generated TargetType row in that scope).
	TargetIdentifierByScope map[string]string `json:"targetIdentifierByScope"`
}

// MutationShaping shapes GetResourceRequestStatus polling for issued
// CloudControl mutations.
type MutationShaping struct {
	// InProgressPolls is how many status polls report IN_PROGRESS before a
	// mutation's terminal status (SUCCESS, or FAILED when a failure matches).
	InProgressPolls int `json:"inProgressPolls,omitempty"`
	// Failures terminate matching mutations FAILED instead of SUCCESS; a
	// failed mutation never rewrites the world's rows.
	Failures []MutationFailure `json:"failures,omitempty"`
}

// MutationFailure selects mutations that terminate FAILED and the typed
// error they carry.
type MutationFailure struct {
	// Operation matches the mutation kind: a generated cloudcontrol/types
	// Operation enum value (CREATE, UPDATE, DELETE).
	Operation string `json:"operation"`
	// TypeName narrows the failure to one resource type; empty matches all.
	TypeName string `json:"type,omitempty"`
	// ErrorCode is a generated cloudcontrol/types HandlerErrorCode enum
	// value, surfaced on the FAILED ProgressEvent.
	ErrorCode string `json:"errorCode"`
	// Message is surfaced as the FAILED event's StatusMessage.
	Message string `json:"message"`
}

type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ResourceType struct {
	TypeName string `json:"typeName"`
	Alias    string `json:"alias,omitempty"`
}

type SchemaFixture struct {
	TypeName         string `json:"type"`
	ProvisioningType string `json:"provisioning"`
	Schema           string `json:"schema"`
}

type ListPage struct {
	Scope         string     `json:"scope"`
	AccountID     string     `json:"accountId"`
	Region        string     `json:"region"`
	TypeName      string     `json:"type"`
	PageToken     string     `json:"pageToken"`
	NextPageToken string     `json:"nextPageToken,omitempty"`
	Resources     []Resource `json:"resources"`
}

type Resource struct {
	Identifier string `json:"identifier"`
	Properties string `json:"properties"`
}

type Detail struct {
	Scope      string `json:"scope"`
	AccountID  string `json:"accountId"`
	Region     string `json:"region"`
	TypeName   string `json:"type"`
	Identifier string `json:"identifier"`
	Properties string `json:"properties"`
}

// LogEventFixture is one CloudWatch Logs event served by FilterLogEvents.
// Timestamp/IngestionTime are epoch milliseconds (the wire unit).
type LogEventFixture struct {
	Scope         string `json:"scope"`
	Region        string `json:"region"`
	LogGroup      string `json:"logGroup"`
	Stream        string `json:"stream"`
	EventID       string `json:"eventId"`
	Timestamp     int64  `json:"timestamp"`
	IngestionTime int64  `json:"ingestionTime,omitempty"`
	Message       string `json:"message"`
}

// TrailEventFixture is one CloudTrail management event served by
// LookupEvents. EventTime is epoch seconds (the wire unit); CloudTrailEvent
// is the raw event JSON document.
type TrailEventFixture struct {
	Scope           string                 `json:"scope"`
	Region          string                 `json:"region"`
	EventID         string                 `json:"eventId"`
	EventName       string                 `json:"eventName"`
	EventSource     string                 `json:"eventSource,omitempty"`
	Username        string                 `json:"username"`
	EventTime       int64                  `json:"eventTime"`
	ReadOnly        bool                   `json:"readOnly,omitempty"`
	Resources       []TrailResourceFixture `json:"resources,omitempty"`
	CloudTrailEvent string                 `json:"cloudTrailEvent"`
}

// TrailResourceFixture is one resource reference on a trail event, matched
// by LookupEvents' ResourceName attribute filter.
type TrailResourceFixture struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// SSMInstanceFixture is one SSM-managed instance record served by
// DescribeInstanceInformation. PingStatus values are the generated
// ssm/types.PingStatus enum strings (Online, ConnectionLost, Inactive);
// empty defaults to Online.
type SSMInstanceFixture struct {
	Region       string `json:"region"`
	InstanceID   string `json:"instanceId"`
	PingStatus   string `json:"pingStatus,omitempty"`
	PlatformName string `json:"platformName,omitempty"`
	AgentVersion string `json:"agentVersion,omitempty"`
}

// DynamoTableFixture is one DynamoDB table served by the mock. Items are
// stored as AttributeValue wire JSON (the DynamoDB JSON format: {"S": "val"},
// {"N": "42"}, etc.) for exact SDK-deserialized fidelity. The key schema
// mirrors the DescribeTable output; GSIs are optional. Items is a slice of
// attribute maps, each map value being a raw DynamoDB AttributeValue JSON
// object ({"S":"..."}, {"N":"..."}, {"BOOL":true}, {"NULL":true}, etc.).
type DynamoTableFixture struct {
	Region string `json:"region"`
	// TableName matches the CloudFormation resource identifier (the "name" in
	// the CloudControl Properties document).
	TableName string              `json:"tableName"`
	PK        string              `json:"pk"`
	PKType    string              `json:"pkType"` // "S", "N", or "B"
	SK        string              `json:"sk,omitempty"`
	SKType    string              `json:"skType,omitempty"`
	GSIs      []DynamoGSIFixture  `json:"gsis,omitempty"`
	Items     []DynamoItemFixture `json:"items,omitempty"`
}

// DynamoGSIFixture is one GSI on a DynamoDB table fixture.
type DynamoGSIFixture struct {
	Name   string `json:"name"`
	PK     string `json:"pk"`
	PKType string `json:"pkType"`
	SK     string `json:"sk,omitempty"`
	SKType string `json:"skType,omitempty"`
}

// DynamoItemFixture is one item in a DynamoDB table fixture. Attrs is a map
// of attribute name → DynamoDB JSON attribute value wire object.
// Example: {"pk": {"S": "user#1"}, "sk": {"S": "profile"}, "age": {"N": "30"}}
type DynamoItemFixture struct {
	Attrs map[string]any `json:"attrs"`
}

// DynamoTableOracle is the oracle for one DynamoDB table's expected state,
// carried in Oracle.DynamoTables for integration assertions.
type DynamoTableOracle struct {
	TableName string   `json:"tableName"`
	PK        string   `json:"pk"`
	SK        string   `json:"sk,omitempty"`
	ItemKeys  []string `json:"itemKeys"` // canonical PK values in fixture order
}

// LambdaFunctionFixture is one Lambda function served by lambda:Invoke.
// The mock echoes the request payload as the response payload. FunctionError,
// when non-empty, is a lambda/types.State enum-shaped error ("Handled" or
// "Unhandled") set on the X-Amz-Function-Error response header. ExecutedVersion
// defaults to "$LATEST".
type LambdaFunctionFixture struct {
	Region          string `json:"region"`
	FunctionName    string `json:"functionName"`
	FunctionError   string `json:"functionError,omitempty"`
	ExecutedVersion string `json:"executedVersion,omitempty"`
}

// SQSQueueFixture is one SQS queue served by the SQS mock operations. Keys and
// shapes derive from generated sqs/types (Message, etc.); the Smithy fidelity
// gate is the real sqs.Client round-trips in mock_sqs_test.go.
//
// ⚠ SIDE-EFFECT NOTE: The mock models ReceiveCount incrementing on each
// ReceiveMessage call (matching the real SQS behavior). DeleteMessage removes
// the message permanently. Visibility-timeout reappearance is NOT modeled —
// this is live-tier-only coverage per the design brief.
type SQSQueueFixture struct {
	Region            string              `json:"region"`
	QueueURL          string              `json:"queueUrl"`
	QueueARN          string              `json:"queueArn"`
	IsFIFO            bool                `json:"isFifo,omitempty"`
	VisibilityTimeout int                 `json:"visibilityTimeout"` // queue's configured default (seconds)
	Messages          []SQSMessageFixture `json:"messages,omitempty"`
}

// SQSMessageFixture seeds one message in the queue. ReceiveCount starts at 0
// and increments on each ReceiveMessage call.
type SQSMessageFixture struct {
	MessageID string `json:"messageId"`
	Body      string `json:"body"`
	// FIFO fields (optional).
	MessageGroupID         string `json:"messageGroupId,omitempty"`
	MessageDeduplicationID string `json:"messageDeduplicationId,omitempty"`
	// SentTimestamp is epoch milliseconds; if zero, the mock uses generation time.
	SentTimestamp int64 `json:"sentTimestamp,omitempty"`
}

// SecretsManagerFixture seeds Secrets Manager secrets for the reveal flow.
// The Value field contains a FAKE / REDACTED string — never a real credential.
// Tests assert on structure and masking, not on the value content.
//
// SECURITY: These fixtures carry FAKE values only. The Smithy fidelity gate
// (mock_secrets_test.go) round-trips through the real SDK client to confirm
// wire compatibility, but must use the FAKE value (e.g., "REDACTED-DEMO"),
// never a real secret.
type SecretsManagerFixture struct {
	Region    string `json:"region"`
	SecretID  string `json:"secretId"`
	VersionID string `json:"versionId"`
	// Value is a FAKE secret string value for testing. Must not be a real credential.
	// Leave empty to simulate a binary secret (BinaryLen will be used instead).
	Value     string `json:"value,omitempty"`
	IsBinary  bool   `json:"isBinary,omitempty"`
	BinaryLen int    `json:"binaryLen,omitempty"`
}

// S3BucketFixture seeds one S3 bucket with objects for the object browser.
type S3BucketFixture struct {
	Region  string            `json:"region"`
	Name    string            `json:"name"`
	Objects []S3ObjectFixture `json:"objects,omitempty"`
}

// S3ObjectFixture is one seeded object. Body is the literal content; ETag is a
// deterministic stand-in (the mock does not compute real MD5s).
type S3ObjectFixture struct {
	Key          string `json:"key"`
	Body         string `json:"body"`
	ContentType  string `json:"contentType,omitempty"`
	StorageClass string `json:"storageClass,omitempty"`
}

// SNSTopicFixture seeds one SNS topic for the SNS mock operations.
// Keys and shapes derive from generated sns/types and the SNS developer
// guide (awsAwsquery protocol); the Smithy fidelity gate is the real
// sns.Client round-trips in mock_sns_test.go.
type SNSTopicFixture struct {
	Region string `json:"region"`
	// TopicARN is the full ARN (used as the CloudControl identifier for AWS::SNS::Topic).
	TopicARN string `json:"topicArn"`
	// DisplayName is the topic's human-friendly display name (may be empty).
	DisplayName string `json:"displayName,omitempty"`
	// SubscriptionsConfirmed is the approximate count returned in GetTopicAttributes.
	SubscriptionsConfirmed int `json:"subscriptionsConfirmed,omitempty"`
}

type MockError struct {
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Scope     string `json:"scope,omitempty"`
	Region    string `json:"region,omitempty"`
	TypeName  string `json:"type,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Status    int    `json:"status"`
	// Times bounds how many matching calls fail: 0 means every call
	// (permanent), N > 0 fails only the first N (transient; the mock counts
	// per error entry).
	Times int `json:"times,omitempty"`
}

type ConfigFiles struct {
	ConfigYAML      string `json:"configYaml"`
	CredentialsYAML string `json:"credentialsYaml"`
	AWSConfig       string `json:"awsConfig"`
	AWSCredentials  string `json:"awsCredentials"`
}

type AWSMock struct {
	RequireSignedRequests bool           `json:"requireSignedRequests"`
	AllowedServices       []string       `json:"allowedServices"`
	ExpectedCalls         []ExpectedCall `json:"expectedCalls"`
}

type ExpectedCall struct {
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Min       int    `json:"min"`
	Max       int    `json:"max,omitempty"`
}

type Oracle struct {
	ActiveScope     string   `json:"activeScope"`
	ActiveScopeKind string   `json:"activeScopeKind"`
	ActiveType      string   `json:"activeType"`
	ExpectedColumns []string `json:"expectedColumns"`
	// Identifiers is the ACTIVE type's identifier set (all scopes) — the
	// exact-match oracle for runs that never leave the startup type
	// (vt_swarm_test.go). AllIdentifiers is the union across every generated
	// type: the action vocabulary includes the type palette, so Bombadil runs
	// legitimately switch the browsed type, and visible rows must come from
	// the WORLD's identifier universe, not the startup type's slice.
	Identifiers      []string            `json:"identifiers"`
	AllIdentifiers   []string            `json:"allIdentifiers"`
	IdentifiersByKey map[string][]string `json:"identifiersByKey"`
	DetailKeys       map[string][]string `json:"detailKeys"`
	Aliases          map[string]string   `json:"aliases"`
	// LogMessagesByGroup is the chronological message list per log group;
	// TrailEventNamesByResource the chronological event-name list per
	// resource identifier. Both exist only in worlds that carry events.
	LogMessagesByGroup        map[string][]string `json:"logMessagesByGroup,omitempty"`
	TrailEventNamesByResource map[string][]string `json:"trailEventNamesByResource,omitempty"`
	// MetricChartLabels is the catalogued metrics-pane chart label set for the
	// active type, in catalog order — the oracle for which charts the metrics
	// pane shows. Present only when the active type is metrics-catalogued.
	MetricChartLabels []string `json:"metricChartLabels,omitempty"`
	// DynamoTables is the expected DynamoDB table state for integration
	// assertions in the DynamoDB viewer tests. Present only in worlds that
	// carry DynamoTables fixtures.
	DynamoTables []DynamoTableOracle `json:"dynamoTables,omitempty"`
	// --- Stream sources wave: alarms + stack events ---
	// AlarmsInAlarm is the seeded names currently in ALARM state (the badge
	// count oracle); AlarmHistorySummaries the chronological StateUpdate
	// summaries per alarm; StackEventRowsByStack the chronological
	// "logicalId/STATUS" rows per stack. Present only in worlds that carry
	// the matching fixtures.
	AlarmsInAlarm         []string            `json:"alarmsInAlarm,omitempty"`
	AlarmHistorySummaries map[string][]string `json:"alarmHistorySummaries,omitempty"`
	StackEventRowsByStack map[string][]string `json:"stackEventRowsByStack,omitempty"`
	// --- end stream sources wave ---
}

type CallRecord struct {
	Timestamp            string         `json:"timestamp"`
	Method               string         `json:"method"`
	Path                 string         `json:"path"`
	Service              string         `json:"service"`
	Operation            string         `json:"operation"`
	Region               string         `json:"region,omitempty"`
	SigningName          string         `json:"signingName,omitempty"`
	AuthorizationPresent bool           `json:"authorizationPresent"`
	Request              map[string]any `json:"request,omitempty"`
	Matched              bool           `json:"matched"`
	Status               int            `json:"status"`
	Error                string         `json:"error,omitempty"`
}

type CallReport struct {
	Observed           map[string]int `json:"observed"`
	Missing            []ExpectedCall `json:"missing,omitempty"`
	UnexpectedServices []string       `json:"unexpectedServices,omitempty"`
	Unmatched          []CallRecord   `json:"unmatched,omitempty"`
	Calls              []CallRecord   `json:"calls"`
}

// --- ECS (ECS exec extra) ---

// ECSTaskFixture seeds one ECS task for the exec surface. Containers hold
// the container list served by DescribeTasks. EnableExecuteCommand gates
// ExecuteCommand: only tasks with it true accept exec.
//
// The session websocket protocol is NOT modeled — ExecuteCommand mints a
// deterministic payload and the plugin handoff is live-tier/manual.
type ECSTaskFixture struct {
	Region               string                `json:"region"`
	Cluster              string                `json:"cluster"`
	ServiceName          string                `json:"serviceName"`
	TaskARN              string                `json:"taskArn"`
	EnableExecuteCommand bool                  `json:"enableExecuteCommand"`
	Containers           []ECSContainerFixture `json:"containers,omitempty"`
}

// ECSContainerFixture is one container within an ECS task fixture.
type ECSContainerFixture struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "RUNNING", "STOPPED", etc.
}

// --- end ECS ---

// --- EKS (service wave slice 6) ---

// EKSClusterFixture seeds one EKS cluster for eks:DescribeCluster: exactly
// the connection material `aws eks update-kubeconfig` reads. Status values
// are the generated eks/types.ClusterStatus enum strings (ACTIVE, CREATING,
// UPDATING, DELETING, FAILED, PENDING); empty defaults to ACTIVE. The CA data
// is a deterministic base64 stand-in, never a real certificate.
type EKSClusterFixture struct {
	Region string `json:"region"`
	// Name is the cluster name (the AWS::EKS::Cluster identifier).
	Name string `json:"name"`
	// ARN is optional; the mock derives a deterministic one when empty.
	ARN string `json:"arn,omitempty"`
	// Endpoint is optional; the mock derives a deterministic one when empty.
	Endpoint string `json:"endpoint,omitempty"`
	// CertificateAuthorityData is optional base64 CA data; the mock derives a
	// deterministic stand-in when empty.
	CertificateAuthorityData string `json:"certificateAuthorityData,omitempty"`
	Status                   string `json:"status,omitempty"`
	Version                  string `json:"version,omitempty"`
}

// --- end EKS ---
