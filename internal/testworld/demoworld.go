package testworld

import (
	"fmt"
	"strings"
	"time"
)

const (
	ingestBucketName     = "customer-ingest-dev"
	ingestIncomingKey    = "incoming/order-042.json"
	ingestProcessedKey   = "processed/order-042.json"
	ingestFunctionName   = "s3-processor-dev"
	ingestPolicyName     = "s3-processed-write-policy"
	ingestPolicyType     = "AWS::IAM::ManagedPolicy"
	ingestPolicyAlias    = "execution-policy"
	ingestLambdaLogGroup = "/aws/lambda/" + ingestFunctionName
)

const ingestPolicySchema = `{
  "typeName": "AWS::IAM::ManagedPolicy",
  "provisioningType": "FULLY_MUTABLE",
  "primaryIdentifier": ["/properties/PolicyName"],
  "properties": {
    "PolicyName": {"type": "string"},
    "Description": {"type": "string"},
    "PolicyDocument": {"type": "object"}
  },
  "handlers": {"read": {}, "list": {}, "create": {}, "update": {}, "delete": {}}
}`

// addIngestDemoWorld layers a narrative README/VHS story onto the generated
// demo world without changing the normal demo profile. The story is intentionally
// explicit rather than corpus-derived so tapes can script stable names.
func addIngestDemoWorld(world *World) {
	if len(world.Regions) == 0 || len(world.Accounts) == 0 {
		return
	}
	region := world.Regions[0]
	scope := scopeID(region)
	accountID := world.Accounts[0].ID

	ensureAllowedService(world, "cloudwatch")
	ensureAllowedService(world, "logs")
	ensureAllowedService(world, "lambda")
	ensureResourceAlias(world, "buckets", "AWS::S3::Bucket")
	ensureResourceAlias(world, "lambda", "AWS::Lambda::Function")
	ensureResourceAlias(world, "policies", ingestPolicyType)
	ensureResourceAlias(world, ingestPolicyAlias, ingestPolicyType)

	addIngestS3(world, scope, accountID, region)
	addIngestLambda(world, scope, accountID, region)
	addIngestPolicy(world, scope, accountID, region)
	addIngestAlarm(world, region)
}

func addIngestS3(world *World, scope, accountID, region string) {
	const typeName = "AWS::S3::Bucket"
	props := mustJSON(map[string]any{"BucketName": ingestBucketName})
	upsertListResource(world, scope, accountID, region, typeName, ingestBucketName, props)
	upsertDetail(world, scope, accountID, region, typeName, ingestBucketName, props)
	appendAllIdentifier(world, ingestBucketName)
	world.S3Buckets = append(world.S3Buckets, S3BucketFixture{
		Region: region,
		Name:   ingestBucketName,
		Objects: []S3ObjectFixture{
			{Key: ingestIncomingKey, Body: `{"orderId":"order-042","status":"uploaded"}`, ContentType: "application/json"},
			{Key: "processed/", Body: "", ContentType: "application/x-directory"},
		},
	})
}

func addIngestLambda(world *World, scope, accountID, region string) {
	const typeName = "AWS::Lambda::Function"
	roleARN := fmt.Sprintf("arn:aws:iam::%s:role/s3-processor-dev-role", accountID)
	props := mustJSON(map[string]any{
		"FunctionName": ingestFunctionName,
		"Runtime":      "python3.12",
		"Handler":      "handler.process",
		"Role":         roleARN,
	})
	upsertListResource(world, scope, accountID, region, typeName, ingestFunctionName, props)
	upsertDetail(world, scope, accountID, region, typeName, ingestFunctionName, props)
	appendAllIdentifier(world, ingestFunctionName)
	world.LambdaFunctions = append(world.LambdaFunctions, LambdaFunctionFixture{
		Region:          region,
		FunctionName:    ingestFunctionName,
		ExecutedVersion: "$LATEST",
	})
	now := time.Now().UTC()
	world.LogEvents = append(world.LogEvents, LogEventFixture{
		Scope:     scope,
		Region:    region,
		LogGroup:  ingestLambdaLogGroup,
		Stream:    ingestFunctionName + "/stream-1",
		EventID:   "ingest-log-access-denied",
		Timestamp: now.Add(-4 * time.Minute).UnixMilli(),
		Message:   "ERROR AccessDenied: s3:PutObject denied for s3://" + ingestBucketName + "/" + ingestProcessedKey,
	})
	if world.Oracle.LogMessagesByGroup == nil {
		world.Oracle.LogMessagesByGroup = map[string][]string{}
	}
	world.Oracle.LogMessagesByGroup[ingestLambdaLogGroup] = append(world.Oracle.LogMessagesByGroup[ingestLambdaLogGroup],
		"ERROR AccessDenied: s3:PutObject denied for s3://"+ingestBucketName+"/"+ingestProcessedKey)
}

func addIngestPolicy(world *World, scope, accountID, region string) {
	ensureResourceType(world, ingestPolicyType, ingestPolicyAlias, ingestPolicySchema)
	props := ingestPolicyProperties(false)
	upsertListResource(world, scope, accountID, region, ingestPolicyType, ingestPolicyName, props)
	upsertDetail(world, scope, accountID, region, ingestPolicyType, ingestPolicyName, props)
	appendAllIdentifier(world, ingestPolicyName)
}

func addIngestAlarm(world *World, region string) {
	now := time.Now().UTC()
	alarm := AlarmFixture{
		Region:       region,
		AlarmName:    "lambda-s3-processor-errors",
		StateValue:   "ALARM",
		StateReason:  "Threshold Crossed: 3 datapoints were greater than 0 errors",
		MetricName:   "Errors",
		Namespace:    "AWS/Lambda",
		StateUpdated: now.Add(-2 * time.Minute).UnixMilli(),
		History: []AlarmHistoryFixture{
			{
				Timestamp: now.Add(-14 * time.Minute).UnixMilli(),
				Summary:   "Alarm updated from OK to ALARM",
				Data: mustJSON(map[string]any{
					"oldState": map[string]any{"stateValue": "OK"},
					"newState": map[string]any{"stateValue": "ALARM", "stateReason": "Lambda processor errors exceeded threshold"},
				}),
			},
		},
	}
	world.Alarms = append(world.Alarms, alarm)
	world.Oracle.AlarmsInAlarm = append(world.Oracle.AlarmsInAlarm, alarm.AlarmName)
	if world.Oracle.AlarmHistorySummaries == nil {
		world.Oracle.AlarmHistorySummaries = map[string][]string{}
	}
	world.Oracle.AlarmHistorySummaries[alarm.AlarmName] = []string{alarm.History[0].Summary}
}

func ingestPolicyProperties(fixed bool) string {
	actions := []string{"s3:GetObject"}
	if fixed {
		actions = append(actions, "s3:PutObject")
	}
	return mustJSON(map[string]any{
		"PolicyName":  ingestPolicyName,
		"Description": "Allows the S3 ingest processor to read incoming objects and write processed output.",
		"PolicyDocument": map[string]any{
			"Version": "2012-10-17",
			"Statement": []map[string]any{
				{
					"Effect":   "Allow",
					"Action":   actions,
					"Resource": "arn:aws:s3:::" + ingestBucketName + "/*",
				},
			},
		},
	})
}

func ensureResourceType(world *World, typeName, alias, schema string) {
	for _, rt := range world.ResourceTypes {
		if rt.TypeName == typeName {
			ensureResourceAlias(world, alias, typeName)
			return
		}
	}
	world.ResourceTypes = append(world.ResourceTypes, ResourceType{TypeName: typeName, Alias: alias})
	world.Schemas = append(world.Schemas, SchemaFixture{
		TypeName:         typeName,
		ProvisioningType: "FULLY_MUTABLE",
		Schema:           schema,
	})
	ensureResourceAlias(world, alias, typeName)
}

func ensureResourceAlias(world *World, alias, typeName string) {
	if world.Oracle.Aliases == nil {
		world.Oracle.Aliases = map[string]string{}
	}
	world.Oracle.Aliases[alias] = typeName
	for i := range world.ResourceTypes {
		if world.ResourceTypes[i].TypeName == typeName && world.ResourceTypes[i].Alias == "" {
			world.ResourceTypes[i].Alias = alias
		}
	}
}

func ensureAllowedService(world *World, service string) {
	for _, existing := range world.AWSMock.AllowedServices {
		if existing == service {
			return
		}
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, service)
}

func upsertListResource(world *World, scope, accountID, region, typeName, identifier, properties string) {
	row := Resource{Identifier: identifier, Properties: properties}
	for i := range world.ListResources {
		page := &world.ListResources[i]
		if page.Region != region || page.TypeName != typeName || page.NextPageToken != "" {
			continue
		}
		for j := range page.Resources {
			if page.Resources[j].Identifier == identifier {
				page.Resources[j] = row
				return
			}
		}
		page.Resources = append(page.Resources, row)
		return
	}
	world.ListResources = append(world.ListResources, ListPage{
		Scope:     scope,
		AccountID: accountID,
		Region:    region,
		TypeName:  typeName,
		Resources: []Resource{row},
	})
}

func upsertDetail(world *World, scope, accountID, region, typeName, identifier, properties string) {
	for i := range world.Details {
		if world.Details[i].Region == region && world.Details[i].TypeName == typeName && world.Details[i].Identifier == identifier {
			world.Details[i].Properties = properties
			return
		}
	}
	world.Details = append(world.Details, Detail{
		Scope:      scope,
		AccountID:  accountID,
		Region:     region,
		TypeName:   typeName,
		Identifier: identifier,
		Properties: properties,
	})
}

func appendAllIdentifier(world *World, identifier string) {
	for _, existing := range world.Oracle.AllIdentifiers {
		if existing == identifier {
			return
		}
	}
	world.Oracle.AllIdentifiers = append(world.Oracle.AllIdentifiers, identifier)
}

type ingestDemoDriver struct {
	policyFixed bool
	completed   bool
}

func newIngestDemoDriver(world World) *ingestDemoDriver {
	return &ingestDemoDriver{policyFixed: ingestWorldPolicyFixed(world)}
}

func ingestWorldPolicyFixed(world World) bool {
	for _, detail := range world.Details {
		if detail.TypeName == ingestPolicyType && detail.Identifier == ingestPolicyName {
			return ingestPolicyAllowsPut(detail.Properties)
		}
	}
	return false
}

func ingestPolicyAllowsPut(properties string) bool {
	return strings.Contains(properties, "s3:PutObject")
}

func (d *ingestDemoDriver) afterCloudControlUpdateLocked(world *World, typeName, identifier, properties string) {
	if typeName == ingestPolicyType && identifier == ingestPolicyName && ingestPolicyAllowsPut(properties) {
		d.policyFixed = true
	}
}

func (d *ingestDemoDriver) afterLambdaInvoke(s *MockServer, region, functionName string) {
	if functionName != ingestFunctionName {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !d.policyFixed {
		appendIngestLogLocked(&s.world, region, "ERROR AccessDenied: s3:PutObject denied for s3://"+ingestBucketName+"/"+ingestProcessedKey)
		return
	}
	if d.completed {
		return
	}
	appendIngestProcessedObjectLocked(&s.world, region)
	appendIngestLogLocked(&s.world, region, "INFO processed s3://"+ingestBucketName+"/"+ingestIncomingKey+" -> s3://"+ingestBucketName+"/"+ingestProcessedKey)
	d.completed = true
}

func appendIngestProcessedObjectLocked(world *World, region string) {
	for i := range world.S3Buckets {
		bucket := &world.S3Buckets[i]
		if bucket.Region != region || bucket.Name != ingestBucketName {
			continue
		}
		objects := bucket.Objects[:0]
		for _, obj := range bucket.Objects {
			if obj.Key != "processed/" {
				objects = append(objects, obj)
			}
		}
		bucket.Objects = objects
		for _, obj := range bucket.Objects {
			if obj.Key == ingestProcessedKey {
				return
			}
		}
		bucket.Objects = append(bucket.Objects, S3ObjectFixture{
			Key:         ingestProcessedKey,
			Body:        `{"orderId":"order-042","status":"processed"}`,
			ContentType: "application/json",
		})
		return
	}
}

func appendIngestLogLocked(world *World, region, message string) {
	eventID := "ingest-log-" + deterministicSuffix(message)
	for _, event := range world.LogEvents {
		if event.EventID == eventID {
			return
		}
	}
	event := LogEventFixture{
		Scope:     scopeID(region),
		Region:    region,
		LogGroup:  ingestLambdaLogGroup,
		Stream:    ingestFunctionName + "/stream-1",
		EventID:   eventID,
		Timestamp: time.Now().UTC().UnixMilli(),
		Message:   message,
	}
	world.LogEvents = append(world.LogEvents, event)
	if world.Oracle.LogMessagesByGroup == nil {
		world.Oracle.LogMessagesByGroup = map[string][]string{}
	}
	world.Oracle.LogMessagesByGroup[ingestLambdaLogGroup] = append(world.Oracle.LogMessagesByGroup[ingestLambdaLogGroup], message)
}
