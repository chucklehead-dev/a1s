package testworld

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"
)

type MockServer struct {
	world     World
	callsPath string
	mu        sync.Mutex
	ingest    *ingestDemoDriver
	// errorHits counts matches per world.Errors index so Times-bounded
	// (transient) errors stop firing once consumed. Guarded by mu.
	errorHits map[int]int
	// mutationRequests tracks issued CloudControl mutation tokens for
	// GetResourceRequestStatus polling, and mutationSeq mints them.
	// Guarded by mu, like errorHits. Mutations rewrite world rows
	// copy-on-write under the same mutex (see mock_mutations.go), so row
	// reads must also hold mu.
	mutationRequests map[string]*mutationRequest
	mutationSeq      int
	// SQS per-server mutable state. All guarded by mu.
	// sqsReceiveCounts tracks ApproximateReceiveCount per (queueURL, messageID).
	// Incremented on each ReceiveMessage call, mirroring the real SQS side-effect.
	sqsReceiveCounts map[string]map[string]int
	// sqsDeletedMessages tracks permanently deleted messages per queueURL.
	sqsDeletedMessages map[string]map[string]bool
	// sqsSentMessages holds messages sent via SendMessage (appended to the queue
	// for subsequent receives).
	sqsSentMessages map[string][]SQSMessageFixture
	// snsPublishedMessages tracks messages published via sns:Publish, keyed by topicARN.
	// Used to verify publish round-trips in mock_sns_test.go.
	snsPublishedMessages map[string][]snsPublishedMessage
}

func NewMockHandler(world World, callsPath string) http.Handler {
	server := &MockServer{world: world, callsPath: callsPath}
	if world.DemoStory == DemoStoryIngest {
		server.ingest = newIngestDemoDriver(world)
	}
	return server
}

func (s *MockServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Lambda Invoke is restJson1 with a path-routed POST and raw bytes as the
	// body. It must be intercepted before body is consumed for operationForRequest
	// (which re-reads the now-exhausted body). The function name is extracted
	// from the path; the raw request reader is passed through for the payload.
	if functionName, ok := routeLambdaInvoke(r); ok {
		auth := r.Header.Get("Authorization")
		_, region := parseCredentialScope(auth)
		world := s.worldSnapshot()
		if region == "" {
			region = firstRegion(world)
		}
		record := CallRecord{
			Timestamp:            time.Now().UTC().Format(time.RFC3339Nano),
			Method:               r.Method,
			Path:                 r.URL.Path,
			Service:              "lambda",
			Operation:            "Invoke",
			Region:               region,
			SigningName:          "lambda",
			AuthorizationPresent: auth != "",
		}
		status, errText := s.invokeLambda(w, world, region, r, functionName)
		record.Status = status
		record.Matched = errText == ""
		record.Error = errText
		s.recordCall(record)
		return
	}

	// EKS is restJson1 routed by HTTP verb/path (GET /clusters/{name}), not
	// X-Amz-Target. Like Lambda it is intercepted before the generic
	// body-consuming dispatch; the handler lives in mock_eks.go.
	if clusterName, ok := routeEKSDescribeCluster(r); ok {
		auth := r.Header.Get("Authorization")
		_, region := parseCredentialScope(auth)
		world := s.worldSnapshot()
		if region == "" {
			region = firstRegion(world)
		}
		status, errText := s.eksDescribeCluster(w, world, region, clusterName)
		s.recordCall(CallRecord{
			Timestamp:            time.Now().UTC().Format(time.RFC3339Nano),
			Method:               r.Method,
			Path:                 r.URL.Path,
			Service:              "eks",
			Operation:            "DescribeCluster",
			Region:               region,
			SigningName:          "eks",
			AuthorizationPresent: auth != "",
			Request:              map[string]any{"name": clusterName},
			Status:               status,
			Matched:              errText == "",
			Error:                errText,
		})
		return
	}

	// S3 is restXml routed by HTTP verb/path/query, not X-Amz-Target. Like
	// Lambda it is intercepted before the generic body-consuming dispatch.
	if bucket, key, ok := routeS3(r); ok {
		auth := r.Header.Get("Authorization")
		_, region := parseCredentialScope(auth)
		world := s.worldSnapshot()
		if region == "" {
			region = firstRegion(world)
		}
		s3body, _ := io.ReadAll(r.Body)
		operation, status, errText := s.serveS3(w, world, region, r, bucket, key, s3body)
		s.recordCall(CallRecord{
			Timestamp:            time.Now().UTC().Format(time.RFC3339Nano),
			Method:               r.Method,
			Path:                 r.URL.Path,
			Service:              "s3",
			Operation:            operation,
			Region:               region,
			SigningName:          "s3",
			AuthorizationPresent: auth != "",
			Status:               status,
			Matched:              errText == "",
			Error:                errText,
		})
		return
	}

	body, _ := io.ReadAll(r.Body)
	operation, params := operationForRequest(r, body)
	service, signingName, region := serviceForRequest(r, operation)
	if restService, restOperation, ok := restRouteForRequest(r); ok {
		// restJson1 services (sso-oidc, sso portal) are identified by URL
		// path: OIDC calls are anonymous and portal calls carry a bearer
		// header, so neither X-Amz-Target nor a SigV4 credential scope
		// exists to route on.
		service, operation = restService, restOperation
		params = restParams(r, body)
	}
	// Helpers that take the whole World take this SNAPSHOT, never s.world:
	// copying the struct reads the row slice headers that mutations rewrite
	// under mu, so an unguarded copy races with concurrent mutation traffic.
	// The snapshot's headers point at copy-on-write arrays, so reading the
	// copy afterwards is safe.
	world := s.worldSnapshot()
	if region == "" {
		region = firstRegion(world)
	}
	record := CallRecord{
		Timestamp:            time.Now().UTC().Format(time.RFC3339Nano),
		Method:               r.Method,
		Path:                 r.URL.Path,
		Service:              service,
		Operation:            operation,
		Region:               region,
		SigningName:          signingName,
		AuthorizationPresent: r.Header.Get("Authorization") != "",
		Request:              params,
	}
	status, errText := s.dispatch(w, world, service, operation, region, params)
	record.Status = status
	record.Matched = errText == ""
	record.Error = errText
	s.recordCall(record)
}

// worldSnapshot copies the served world under mu, synchronizing with the
// copy-on-write row rewrites in mock_mutations.go.
func (s *MockServer) worldSnapshot() World {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world
}

func operationForRequest(r *http.Request, body []byte) (string, map[string]any) {
	if target := r.Header.Get("X-Amz-Target"); target != "" {
		op := target
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			op = target[idx+1:]
		}
		params := map[string]any{}
		_ = json.Unmarshal(body, &params)
		return op, params
	}

	values, _ := url.ParseQuery(string(body))
	if len(values) == 0 {
		values = r.URL.Query()
	}
	params := make(map[string]any, len(values))
	for key, vals := range values {
		if len(vals) == 1 {
			params[key] = vals[0]
		} else {
			copied := append([]string(nil), vals...)
			params[key] = copied
		}
	}
	action := valueString(params, "Action")
	return action, params
}

func serviceForRequest(r *http.Request, operation string) (string, string, string) {
	auth := r.Header.Get("Authorization")
	signingName, region := parseCredentialScope(auth)
	switch signingName {
	case "cloudcontrolapi":
		return "cloudcontrol", signingName, region
	case "cloudformation", "sts", "cloudtrail", "logs", "ssm", "lambda", "kinesis", "dynamodb", "sqs", "secretsmanager", "sns", "ecs", "eks":
		return signingName, signingName, region
	case "states":
		// SFN's signing name is "states".
		return "states", signingName, region
	case "monitoring":
		// CloudWatch's signing name is "monitoring"; the app's service id is
		// "cloudwatch".
		return "cloudwatch", signingName, region
	}
	switch operation {
	case "GetCallerIdentity", "AssumeRole":
		return "sts", signingName, region
	case "ListTypes", "DescribeType", "DescribeStackEvents":
		return "cloudformation", signingName, region
	case "ListResources", "GetResource",
		"CreateResource", "UpdateResource", "DeleteResource", "GetResourceRequestStatus":
		return "cloudcontrol", signingName, region
	case "FilterLogEvents":
		return "logs", signingName, region
	case "LookupEvents":
		return "cloudtrail", signingName, region
	case "GetMetricData", "DescribeAlarms", "DescribeAlarmHistory":
		return "cloudwatch", signingName, region
	case "DescribeInstanceInformation", "StartSession":
		return "ssm", signingName, region
	case "ListShards", "GetShardIterator", "GetRecords", "PutRecord":
		return "kinesis", signingName, region
	case "DescribeTable", "Query", "Scan", "PutItem", "DeleteItem", "GetItem":
		return "dynamodb", signingName, region
	case "ListExecutions", "DescribeExecution", "StartExecution":
		return "states", signingName, region
	case "ListTasks", "DescribeTasks", "ExecuteCommand":
		return "ecs", signingName, region
	default:
		return signingName, signingName, region
	}
}

func parseCredentialScope(auth string) (string, string) {
	const marker = "Credential="
	idx := strings.Index(auth, marker)
	if idx < 0 {
		return "", ""
	}
	rest := auth[idx+len(marker):]
	end := strings.IndexAny(rest, ", ")
	if end >= 0 {
		rest = rest[:end]
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 5 {
		return "", ""
	}
	return parts[3], parts[2]
}

func (s *MockServer) dispatch(w http.ResponseWriter, world World, service, operation, region string, params map[string]any) (int, string) {
	if world.AWSMock.RequireSignedRequests && len(world.AWSMock.AllowedServices) > 0 && service == "" {
		writeAWSJSONError(w, http.StatusForbidden, "InvalidSignatureException", "missing or unrecognized signing service")
		return http.StatusForbidden, "missing signing service"
	}
	if !allowedService(world, service) {
		writeAWSJSONError(w, http.StatusBadRequest, "UnknownOperationException", "service is not allowed by this scenario")
		return http.StatusBadRequest, "unexpected service " + service
	}

	switch service + "." + operation {
	case "sts.GetCallerIdentity":
		writeXML(w, stsIdentityXML(world))
		return http.StatusOK, ""
	case "sts.AssumeRole":
		writeXML(w, stsAssumeRoleXML(world, params))
		return http.StatusOK, ""
	case "cloudformation.ListTypes":
		writeXML(w, cfnListTypesXML(world))
		return http.StatusOK, ""
	case "cloudformation.DescribeType":
		return s.describeType(w, valueString(params, "TypeName"))
	case "cloudcontrol.ListResources":
		return s.listResources(w, region, valueString(params, "TypeName"), valueString(params, "NextToken"))
	case "cloudcontrol.GetResource":
		return s.getResource(w, region, valueString(params, "TypeName"), valueString(params, "Identifier"))
	case "cloudcontrol.CreateResource":
		return s.createResource(w, region, params)
	case "cloudcontrol.UpdateResource":
		return s.updateResource(w, region, params)
	case "cloudcontrol.DeleteResource":
		return s.deleteResource(w, region, params)
	case "cloudcontrol.GetResourceRequestStatus":
		return s.getResourceRequestStatus(w, params)
	case "logs.FilterLogEvents":
		return s.filterLogEvents(w, world, region, params)
	case "cloudtrail.LookupEvents":
		return s.lookupTrailEvents(w, world, region, params)
	case "cloudwatch.GetMetricData":
		return s.getMetricData(w, world, region, params)
	case "cloudwatch.DescribeAlarms":
		return s.describeAlarms(w, world, region, params)
	case "cloudwatch.DescribeAlarmHistory":
		return s.describeAlarmHistory(w, world, region, params)
	case "cloudformation.DescribeStackEvents":
		return s.describeStackEvents(w, world, region, params)
	case "ssm.DescribeInstanceInformation":
		return s.describeInstanceInformation(w, world, region, params)
	case "ssm.StartSession":
		return s.startSSMSession(w, world, region, params)
	case "kinesis.ListShards":
		return s.listShards(w, world, region, params)
	case "kinesis.GetShardIterator":
		return s.getShardIterator(w, world, region, params)
	case "kinesis.GetRecords":
		return s.getRecords(w, world, region, params)
	case "kinesis.PutRecord":
		return s.putRecord(w, world, region, params)
	case "dynamodb.DescribeTable":
		return s.dynamoDescribeTable(w, world, region, params)
	case "dynamodb.Query":
		return s.dynamoQuery(w, world, region, params)
	case "dynamodb.Scan":
		return s.dynamoScan(w, world, region, params)
	case "dynamodb.PutItem":
		return s.dynamoPutItem(w, world, region, params)
	case "dynamodb.DeleteItem":
		return s.dynamoDeleteItem(w, world, region, params)
	case "dynamodb.GetItem":
		return s.dynamoGetItem(w, world, region, params)
	case "sqs.GetQueueAttributes":
		return s.sqsGetQueueAttributes(w, world, region, params)
	case "sqs.ReceiveMessage":
		return s.sqsReceiveMessage(w, world, region, params)
	case "sqs.DeleteMessage":
		return s.sqsDeleteMessage(w, world, region, params)
	case "sqs.SendMessage":
		return s.sqsSendMessage(w, world, region, params)
	case "sqs.StartMessageMoveTask":
		return s.sqsStartMessageMoveTask(w, world, region, params)
	case "states.ListExecutions":
		return s.listExecutions(w, world, region, params)
	case "states.DescribeExecution":
		return s.describeExecution(w, world, region, params)
	case "states.StartExecution":
		return s.startExecution(w, world, region, params)
	case "secretsmanager.GetSecretValue":
		return s.secretsManagerGetSecretValue(w, world, region, params)
	case "secretsmanager.DescribeSecret":
		return s.secretsManagerDescribeSecret(w, world, region, params)
	case "sns.Publish":
		return s.snsPublish(w, world, region, params)
	case "sns.GetTopicAttributes":
		return s.snsGetTopicAttributes(w, world, region, params)
	// --- ECS (ECS exec extra) ---
	case "ecs.ListTasks":
		return s.ecsListTasks(w, world, region, params)
	case "ecs.DescribeTasks":
		return s.ecsDescribeTasks(w, world, region, params)
	case "ecs.ExecuteCommand":
		return s.ecsExecuteCommand(w, world, region, params)
	// --- end ECS ---
	case "ssooidc.RegisterClient":
		return s.oidcRegisterClient(w, params)
	case "ssooidc.StartDeviceAuthorization":
		return s.oidcStartDeviceAuthorization(w, params)
	case "ssooidc.CreateToken":
		return s.oidcCreateToken(w, params)
	case "sso.ListAccounts":
		return s.ssoListAccounts(w, params)
	case "sso.ListAccountRoles":
		return s.ssoListAccountRoles(w, params)
	case "account.ListRegions":
		return s.listRegions(w, params)
	default:
		writeAWSJSONError(w, http.StatusBadRequest, "UnknownOperationException", "operation is not modeled by this harness")
		return http.StatusBadRequest, "unexpected operation " + service + "." + operation
	}
}

func (s *MockServer) describeType(w http.ResponseWriter, typeName string) (int, string) {
	for _, schema := range s.world.Schemas {
		if schema.TypeName == typeName {
			writeXML(w, cfnDescribeTypeXML(schema))
			return http.StatusOK, ""
		}
	}
	writeAWSErrorXML(w, http.StatusBadRequest, "TypeNotFoundException", "type not found")
	return http.StatusBadRequest, "type not found " + typeName
}

func (s *MockServer) listResources(w http.ResponseWriter, region, typeName, nextToken string) (int, string) {
	scope := scopeID(region)
	if errFixture, ok := s.mockError("cloudcontrol", "ListResources", scope, region, typeName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// A fixture error is a MODELED interaction: the scenario asked for
		// it, so the call is matched (empty errText) — otherwise every
		// error-bearing world fails CheckCalls on its own deliberate 403s.
		return errFixture.Status, ""
	}
	// Row reads hold mu: mutations rewrite pages copy-on-write under it.
	s.mu.Lock()
	page, found := s.findListPageLocked(region, typeName, nextToken)
	s.mu.Unlock()
	if found {
		writeAWSJSON(w, map[string]any{
			"TypeName":             typeName,
			"NextToken":            emptyToNil(page.NextPageToken),
			"ResourceDescriptions": wireResources(page.Resources),
		})
		return http.StatusOK, ""
	}
	writeAWSJSONError(w, http.StatusBadRequest, "TypeNotFoundException", "resource page not found")
	return http.StatusBadRequest, "resource page not found " + region + " " + typeName
}

func (s *MockServer) getResource(w http.ResponseWriter, region, typeName, identifier string) (int, string) {
	scope := scopeID(region)
	if errFixture, ok := s.mockError("cloudcontrol", "GetResource", scope, region, typeName); ok {
		writeAWSJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		// Modeled fixture error — matched; see listResources.
		return errFixture.Status, ""
	}
	// Row reads hold mu: mutations rewrite details copy-on-write under it.
	s.mu.Lock()
	detail, found := s.findDetailLocked(region, typeName, identifier)
	s.mu.Unlock()
	if found {
		writeAWSJSON(w, map[string]any{
			"TypeName": typeName,
			"ResourceDescription": wireResource(Resource{
				Identifier: detail.Identifier,
				Properties: detail.Properties,
			}),
		})
		return http.StatusOK, ""
	}
	writeAWSJSONError(w, http.StatusNotFound, "ResourceNotFoundException", "resource detail not found")
	// A 404 for a type the world doesn't define at all is a MODELED response:
	// related-jump peeks legitimately fetch catalog references whose target
	// type was never materialized (e.g. ScalingPolicy -> AutoScalingGroup).
	// An unknown identifier on a type the world DOES define stays unmatched —
	// that shape still signals an app bug (a garbage or truncated fetch).
	for _, rt := range s.world.ResourceTypes {
		if rt.TypeName == typeName {
			return http.StatusNotFound, "resource detail not found " + region + " " + typeName + " " + identifier
		}
	}
	return http.StatusNotFound, ""
}

func (s *MockServer) mockError(service, operation, scope, region, typeName string) (MockError, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, errFixture := range s.world.Errors {
		if errFixture.Service != service || errFixture.Operation != operation {
			continue
		}
		if errFixture.Scope != "" && errFixture.Scope != scope {
			continue
		}
		if errFixture.Region != "" && errFixture.Region != region {
			continue
		}
		if errFixture.TypeName != "" && errFixture.TypeName != typeName {
			continue
		}
		// A Times-bounded (transient) error stops matching once consumed.
		if errFixture.Times > 0 {
			if s.errorHits[i] >= errFixture.Times {
				continue
			}
			if s.errorHits == nil {
				s.errorHits = map[int]int{}
			}
			s.errorHits[i]++
		}
		if errFixture.Status == 0 {
			errFixture.Status = http.StatusBadRequest
		}
		return errFixture, true
	}
	return MockError{}, false
}

func (s *MockServer) recordCall(record CallRecord) {
	if s.callsPath == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(s.callsPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_ = json.NewEncoder(f).Encode(record)
}

func LoadWorld(path string) (World, error) {
	var world World
	raw, err := os.ReadFile(path)
	if err != nil {
		return world, err
	}
	if err := json.Unmarshal(raw, &world); err != nil {
		return world, err
	}
	return world, nil
}

func LoadCalls(path string) ([]CallRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	var calls []CallRecord
	for {
		var call CallRecord
		if err := dec.Decode(&call); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		calls = append(calls, call)
	}
	return calls, nil
}

func CheckCalls(world World, calls []CallRecord) CallReport {
	observed := map[string]int{}
	var unexpected []string
	var unmatched []CallRecord
	allowed := map[string]bool{}
	for _, service := range world.AWSMock.AllowedServices {
		allowed[service] = true
	}
	for _, call := range calls {
		key := call.Service + "." + call.Operation
		observed[key]++
		if call.Service != "" && len(allowed) > 0 && !allowed[call.Service] {
			unexpected = append(unexpected, call.Service)
		}
		if !call.Matched {
			unmatched = append(unmatched, call)
		}
	}
	var missing []ExpectedCall
	for _, expected := range world.AWSMock.ExpectedCalls {
		got := observed[expected.Service+"."+expected.Operation]
		if got < expected.Min || (expected.Max > 0 && got > expected.Max) {
			missing = append(missing, expected)
		}
	}
	sort.Strings(unexpected)
	return CallReport{
		Observed:           observed,
		Missing:            missing,
		UnexpectedServices: dedupeStrings(unexpected),
		Unmatched:          unmatched,
		Calls:              calls,
	}
}

func (r CallReport) Passed() bool {
	return len(r.Missing) == 0 && len(r.UnexpectedServices) == 0 && len(r.Unmatched) == 0
}

func valueString(params map[string]any, key string) string {
	if params == nil {
		return ""
	}
	switch v := params[key].(type) {
	case string:
		return v
	case []string:
		if len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

func allowedService(world World, service string) bool {
	if service == "" || len(world.AWSMock.AllowedServices) == 0 {
		return true
	}
	for _, allowed := range world.AWSMock.AllowedServices {
		if service == allowed {
			return true
		}
	}
	return false
}

func firstRegion(world World) string {
	if len(world.Regions) > 0 {
		return world.Regions[0]
	}
	return "us-east-1"
}

func firstAccount(world World) Account {
	if len(world.Accounts) > 0 {
		return world.Accounts[0]
	}
	return Account{ID: "111111111111", Name: "Mock"}
}

func writeAWSJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAWSJSONError(w http.ResponseWriter, status int, code, message string) {
	if status == 0 {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	w.Header().Set("X-Amzn-ErrorType", code)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"__type":  code,
		"message": message,
	})
}

func writeXML(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

func writeAWSErrorXML(w http.ResponseWriter, status int, code, message string) {
	if status == 0 {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<ErrorResponse><Error><Type>Sender</Type><Code>%s</Code><Message>%s</Message></Error><RequestId>mock-request</RequestId></ErrorResponse>`,
		xmlEscape(code), xmlEscape(message))
}

func stsIdentityXML(world World) string {
	account := firstAccount(world)
	return fmt.Sprintf(`<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult><Account>%s</Account><Arn>arn:aws:sts::%s:assumed-role/a1s-mock/session</Arn><UserId>A1SMOCKUSER</UserId></GetCallerIdentityResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></GetCallerIdentityResponse>`,
		xmlEscape(account.ID), xmlEscape(account.ID))
}

// stsAssumeRoleXML renders deterministic fake session credentials for
// AssumeRole. STS speaks awsQuery (XML), so the generated Output structs
// cannot be marshalled directly; instead the response is BUILT from the
// generated types (ststypes.Credentials, ststypes.AssumedRoleUser) so every
// element name and the shape come from the smithy model, and the template
// below only serializes those structs. The real sts.Client round-trip in
// mock_test.go is the fidelity gate.
func stsAssumeRoleXML(world World, params map[string]any) string {
	account := firstAccount(world)
	roleArn := valueString(params, "RoleArn")
	sessionName := valueString(params, "RoleSessionName")
	if sessionName == "" {
		sessionName = "a1s-mock-session"
	}
	suffix := deterministicSuffix(roleArn + "|" + sessionName)
	credentials := ststypes.Credentials{
		AccessKeyId:     aws.String("ASIAMOCK" + suffix),
		SecretAccessKey: aws.String("mock-secret-" + strings.ToLower(suffix)),
		SessionToken:    aws.String("mock-session-token-" + strings.ToLower(suffix)),
		// Expiration is the one non-deterministic field: session credentials
		// must outlive the run to be usable.
		Expiration: aws.Time(time.Now().Add(time.Hour).UTC()),
	}
	user := ststypes.AssumedRoleUser{
		Arn:           aws.String(fmt.Sprintf("arn:aws:sts::%s:assumed-role/%s/%s", account.ID, roleNameFromArn(roleArn), sessionName)),
		AssumedRoleId: aws.String("AROAMOCK" + suffix + ":" + sessionName),
	}
	return fmt.Sprintf(`<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult><Credentials><AccessKeyId>%s</AccessKeyId><SecretAccessKey>%s</SecretAccessKey><SessionToken>%s</SessionToken><Expiration>%s</Expiration></Credentials><AssumedRoleUser><AssumedRoleId>%s</AssumedRoleId><Arn>%s</Arn></AssumedRoleUser></AssumeRoleResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></AssumeRoleResponse>`,
		xmlEscape(aws.ToString(credentials.AccessKeyId)),
		xmlEscape(aws.ToString(credentials.SecretAccessKey)),
		xmlEscape(aws.ToString(credentials.SessionToken)),
		xmlEscape(aws.ToTime(credentials.Expiration).Format("2006-01-02T15:04:05Z")),
		xmlEscape(aws.ToString(user.AssumedRoleId)),
		xmlEscape(aws.ToString(user.Arn)))
}

func roleNameFromArn(roleArn string) string {
	if idx := strings.LastIndex(roleArn, "/"); idx >= 0 && idx+1 < len(roleArn) {
		return roleArn[idx+1:]
	}
	return "mock-role"
}

// deterministicSuffix derives a short uppercase token from its input so
// repeated identical requests mint identical fake credentials.
func deterministicSuffix(input string) string {
	h := fnv.New32a()
	_, _ = io.WriteString(h, input)
	return fmt.Sprintf("%08X", h.Sum32())
}

func cfnListTypesXML(world World) string {
	var b strings.Builder
	b.WriteString(`<ListTypesResponse xmlns="http://cloudformation.amazonaws.com/doc/2010-05-15/"><ListTypesResult><TypeSummaries>`)
	for _, rt := range world.ResourceTypes {
		fmt.Fprintf(&b, `<member><Type>RESOURCE</Type><TypeName>%s</TypeName><ProvisioningType>%s</ProvisioningType><Visibility>PUBLIC</Visibility></member>`,
			xmlEscape(rt.TypeName), xmlEscape(provisioningTypeFor(world, rt.TypeName)))
	}
	b.WriteString(`</TypeSummaries></ListTypesResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></ListTypesResponse>`)
	return b.String()
}

// provisioningTypeFor resolves a type's provisioning behavior from its world
// schema fixture, defaulting to FULLY_MUTABLE when the fixture is silent.
// Values are the generated cloudformation/types ProvisioningType enum strings.
func provisioningTypeFor(world World, typeName string) string {
	for _, schema := range world.Schemas {
		if schema.TypeName == typeName && schema.ProvisioningType != "" {
			return schema.ProvisioningType
		}
	}
	return "FULLY_MUTABLE"
}

// cfnDescribeTypeXML renders one type description. A fixture WITHOUT a schema
// document omits the <Schema> element entirely (registry types can publish no
// schema), so the generated client decodes a nil Schema rather than "".
func cfnDescribeTypeXML(schema SchemaFixture) string {
	provisioning := schema.ProvisioningType
	if provisioning == "" {
		provisioning = "FULLY_MUTABLE"
	}
	schemaElement := ""
	if schema.Schema != "" {
		schemaElement = "<Schema>" + xmlEscape(schema.Schema) + "</Schema>"
	}
	return fmt.Sprintf(`<DescribeTypeResponse xmlns="http://cloudformation.amazonaws.com/doc/2010-05-15/"><DescribeTypeResult><Type>RESOURCE</Type><TypeName>%s</TypeName><ProvisioningType>%s</ProvisioningType>%s</DescribeTypeResult><ResponseMetadata><RequestId>mock-request</RequestId></ResponseMetadata></DescribeTypeResponse>`,
		xmlEscape(schema.TypeName), xmlEscape(provisioning), schemaElement)
}

func xmlEscape(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

func emptyToNil(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func wireResources(resources []Resource) []map[string]string {
	out := make([]map[string]string, 0, len(resources))
	for _, resource := range resources {
		out = append(out, wireResource(resource))
	}
	return out
}

func wireResource(resource Resource) map[string]string {
	return map[string]string{
		"Identifier": resource.Identifier,
		"Properties": resource.Properties,
	}
}

func dedupeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := values[:0]
	var last string
	for i, value := range values {
		if i == 0 || value != last {
			out = append(out, value)
			last = value
		}
	}
	return out
}
