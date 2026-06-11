package testworld

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	cctypes "github.com/aws/aws-sdk-go-v2/service/cloudcontrol/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

func TestMockServerSpeaksModeledAWSProtocols(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 11, Profile: ProfileDetailHeavy, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)

	endpoint := server.URL
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	ctx := context.Background()

	stsClient := sts.New(sts.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})
	identity, err := stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		t.Fatalf("GetCallerIdentity: %v", err)
	}
	if got := aws.ToString(identity.Account); got != world.Accounts[0].ID {
		t.Fatalf("account = %q, want %q", got, world.Accounts[0].ID)
	}

	cfnClient := cloudformation.New(cloudformation.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})
	typesOut, err := cfnClient.ListTypes(ctx, &cloudformation.ListTypesInput{})
	if err != nil {
		t.Fatalf("ListTypes: %v", err)
	}
	if len(typesOut.TypeSummaries) != len(world.ResourceTypes) {
		t.Fatalf("type summaries = %d, want %d", len(typesOut.TypeSummaries), len(world.ResourceTypes))
	}
	describeOut, err := cfnClient.DescribeType(ctx, &cloudformation.DescribeTypeInput{TypeName: aws.String(world.Oracle.ActiveType)})
	if err != nil {
		t.Fatalf("DescribeType: %v", err)
	}
	if aws.ToString(describeOut.Schema) == "" {
		t.Fatal("DescribeType returned empty schema")
	}

	ccClient := cloudcontrol.New(cloudcontrol.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(endpoint)})
	listOut, err := ccClient.ListResources(ctx, &cloudcontrol.ListResourcesInput{TypeName: aws.String(world.Oracle.ActiveType)})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(listOut.ResourceDescriptions) != len(world.Oracle.IdentifiersByKey["mock-us-east-1"]) {
		t.Fatalf("resource descriptions = %d, want %d", len(listOut.ResourceDescriptions), len(world.Oracle.IdentifiersByKey["mock-us-east-1"]))
	}
	first := listOut.ResourceDescriptions[0]
	detailOut, err := ccClient.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(world.Oracle.ActiveType),
		Identifier: first.Identifier,
	})
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}
	if detailOut.ResourceDescription == nil || aws.ToString(detailOut.ResourceDescription.Identifier) != aws.ToString(first.Identifier) {
		t.Fatalf("detail output = %#v, want identifier %s", detailOut.ResourceDescription, aws.ToString(first.Identifier))
	}

	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if !report.Passed() {
		t.Fatalf("call report did not pass: %#v", report)
	}
}

// TestMockServerModelsAssumeRole drives the REAL generated sts.Client against
// the mock — the round-trip through the SDK's awsQuery deserializer is what
// proves the XML shape matches the smithy model.
func TestMockServerModelsAssumeRole(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)

	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	ctx := context.Background()
	stsClient := sts.New(sts.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})

	input := &sts.AssumeRoleInput{
		RoleArn:         aws.String("arn:aws:iam::111111111111:role/a1s-demo"),
		RoleSessionName: aws.String("vhs"),
	}
	out, err := stsClient.AssumeRole(ctx, input)
	if err != nil {
		t.Fatalf("AssumeRole: %v", err)
	}
	if out.Credentials == nil || out.AssumedRoleUser == nil {
		t.Fatalf("AssumeRole output missing credentials or user: %#v", out)
	}
	if aws.ToString(out.Credentials.AccessKeyId) == "" ||
		aws.ToString(out.Credentials.SecretAccessKey) == "" ||
		aws.ToString(out.Credentials.SessionToken) == "" {
		t.Fatalf("credentials have empty fields: %#v", out.Credentials)
	}
	if !aws.ToTime(out.Credentials.Expiration).After(time.Now()) {
		t.Errorf("expiration %v is not in the future", out.Credentials.Expiration)
	}
	userArn := aws.ToString(out.AssumedRoleUser.Arn)
	if !strings.Contains(userArn, "assumed-role/a1s-demo/vhs") {
		t.Errorf("assumed role user ARN = %q, want role and session names", userArn)
	}

	// Identical requests mint identical fake credentials (deterministic).
	again, err := stsClient.AssumeRole(ctx, input)
	if err != nil {
		t.Fatalf("second AssumeRole: %v", err)
	}
	if aws.ToString(again.Credentials.AccessKeyId) != aws.ToString(out.Credentials.AccessKeyId) {
		t.Errorf("access key changed between identical requests: %q vs %q",
			aws.ToString(again.Credentials.AccessKeyId), aws.ToString(out.Credentials.AccessKeyId))
	}

	// Modeled responses are Matched: the call report must show no unmatched
	// calls and no unexpected services (sts is already allowed).
	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if len(report.Unmatched) != 0 || len(report.UnexpectedServices) != 0 {
		t.Fatalf("AssumeRole must be a matched, allowed call: %#v", report)
	}
	if report.Observed["sts.AssumeRole"] != 2 {
		t.Errorf("observed sts.AssumeRole = %d, want 2", report.Observed["sts.AssumeRole"])
	}
}

// TestMockServerModelsSSODeviceAuthAndPortal walks the full SSO credential
// flow through the REAL generated clients — RegisterClient, device
// authorization, the device_code and refresh_token CreateToken grants, then
// the portal's account/role listing — so the restJson1 wire shapes
// (camelCase keys, path routing, bearer-token header) are proven against
// the SDK's own serializers and deserializers.
func TestMockServerModelsSSODeviceAuthAndPortal(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)
	ctx := context.Background()

	// OIDC calls are anonymous, exactly as the app constructs its client.
	oidc := ssooidc.New(ssooidc.Options{
		Region:       "us-east-1",
		Credentials:  aws.AnonymousCredentials{},
		BaseEndpoint: aws.String(server.URL),
	})

	reg, err := oidc.RegisterClient(ctx, &ssooidc.RegisterClientInput{
		ClientName: aws.String("a1s"),
		ClientType: aws.String("public"),
		GrantTypes: []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"},
	})
	if err != nil {
		t.Fatalf("RegisterClient: %v", err)
	}
	if aws.ToString(reg.ClientId) == "" || aws.ToString(reg.ClientSecret) == "" {
		t.Fatalf("registration missing client material: %#v", reg)
	}
	if reg.ClientSecretExpiresAt <= time.Now().Unix() {
		t.Errorf("clientSecretExpiresAt = %d, want a future epoch", reg.ClientSecretExpiresAt)
	}

	device, err := oidc.StartDeviceAuthorization(ctx, &ssooidc.StartDeviceAuthorizationInput{
		ClientId:     reg.ClientId,
		ClientSecret: reg.ClientSecret,
		StartUrl:     aws.String("https://mock.awsapps.com/start"),
	})
	if err != nil {
		t.Fatalf("StartDeviceAuthorization: %v", err)
	}
	if aws.ToString(device.DeviceCode) == "" || aws.ToString(device.UserCode) == "" {
		t.Fatalf("device authorization missing codes: %#v", device)
	}
	if !strings.Contains(aws.ToString(device.VerificationUriComplete), aws.ToString(device.UserCode)) {
		t.Errorf("verificationUriComplete %q does not embed user code %q",
			aws.ToString(device.VerificationUriComplete), aws.ToString(device.UserCode))
	}
	if device.Interval <= 0 || device.ExpiresIn <= 0 {
		t.Errorf("interval/expiresIn = %d/%d, want positive seconds", device.Interval, device.ExpiresIn)
	}

	token, err := oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     reg.ClientId,
		ClientSecret: reg.ClientSecret,
		GrantType:    aws.String("urn:ietf:params:oauth:grant-type:device_code"),
		DeviceCode:   device.DeviceCode,
	})
	if err != nil {
		t.Fatalf("CreateToken (device_code): %v", err)
	}
	if aws.ToString(token.AccessToken) == "" || aws.ToString(token.RefreshToken) == "" {
		t.Fatalf("token output missing material: %#v", token)
	}
	if aws.ToString(token.TokenType) != "Bearer" || token.ExpiresIn <= 0 {
		t.Errorf("tokenType/expiresIn = %q/%d, want Bearer with positive seconds",
			aws.ToString(token.TokenType), token.ExpiresIn)
	}

	refreshed, err := oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     reg.ClientId,
		ClientSecret: reg.ClientSecret,
		GrantType:    aws.String("refresh_token"),
		RefreshToken: token.RefreshToken,
	})
	if err != nil {
		t.Fatalf("CreateToken (refresh_token): %v", err)
	}
	if aws.ToString(refreshed.AccessToken) == "" {
		t.Fatalf("refresh grant returned no access token: %#v", refreshed)
	}

	// Portal calls authenticate with the bearer token, as the app does.
	portal := sso.New(sso.Options{
		Region:       "us-east-1",
		Credentials:  aws.AnonymousCredentials{},
		BaseEndpoint: aws.String(server.URL),
	})
	accounts, err := portal.ListAccounts(ctx, &sso.ListAccountsInput{AccessToken: token.AccessToken})
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(accounts.AccountList) != len(world.Accounts) {
		t.Fatalf("account list = %d entries, want %d", len(accounts.AccountList), len(world.Accounts))
	}
	first := accounts.AccountList[0]
	if aws.ToString(first.AccountId) != world.Accounts[0].ID || aws.ToString(first.AccountName) == "" {
		t.Errorf("account info = %#v, want world account %s", first, world.Accounts[0].ID)
	}

	roles, err := portal.ListAccountRoles(ctx, &sso.ListAccountRolesInput{
		AccessToken: token.AccessToken,
		AccountId:   first.AccountId,
	})
	if err != nil {
		t.Fatalf("ListAccountRoles: %v", err)
	}
	if len(roles.RoleList) == 0 {
		t.Fatal("role list is empty")
	}
	for _, role := range roles.RoleList {
		if aws.ToString(role.RoleName) == "" || aws.ToString(role.AccountId) != world.Accounts[0].ID {
			t.Errorf("role info = %#v, want a named role in account %s", role, world.Accounts[0].ID)
		}
	}

	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if len(report.Unmatched) != 0 || len(report.UnexpectedServices) != 0 {
		t.Fatalf("SSO calls must be matched and allowed: %#v", report)
	}
	for _, key := range []string{
		"ssooidc.RegisterClient",
		"ssooidc.StartDeviceAuthorization",
		"ssooidc.CreateToken",
		"sso.ListAccounts",
		"sso.ListAccountRoles",
	} {
		if report.Observed[key] == 0 {
			t.Errorf("call report did not observe %s: %#v", key, report.Observed)
		}
	}
}

// TestMockServerModelsCloudControlMutations drives create → poll → refresh,
// update → poll → re-read, and delete → poll → vanish through the REAL
// generated cloudcontrol.Client, proving the awsJson1.0 ProgressEvent wire
// shape (enums, epoch-seconds EventTime, request tokens) against the SDK's
// own deserializer and that mutations rewrite the served world's rows.
func TestMockServerModelsCloudControlMutations(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileMutationCancel, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)
	ctx := context.Background()
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	cc := cloudcontrol.New(cloudcontrol.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})

	typeName := world.Oracle.ActiveType
	idName := testSchemaPrimaryIdentifier(t, world, typeName)

	pollToSuccess := func(token *string) {
		t.Helper()
		status, err := cc.GetResourceRequestStatus(ctx, &cloudcontrol.GetResourceRequestStatusInput{RequestToken: token})
		if err != nil {
			t.Fatalf("GetResourceRequestStatus: %v", err)
		}
		if got := status.ProgressEvent.OperationStatus; got != cctypes.OperationStatusSuccess {
			t.Fatalf("poll status = %v, want SUCCESS", got)
		}
	}
	listIdentifiers := func() []string {
		t.Helper()
		out, err := cc.ListResources(ctx, &cloudcontrol.ListResourcesInput{TypeName: aws.String(typeName)})
		if err != nil {
			t.Fatalf("ListResources: %v", err)
		}
		ids := make([]string, 0, len(out.ResourceDescriptions))
		for _, rd := range out.ResourceDescriptions {
			ids = append(ids, aws.ToString(rd.Identifier))
		}
		return ids
	}
	baseline := len(listIdentifiers())

	// CREATE: accepted IN_PROGRESS, polled to SUCCESS, visible on refresh.
	created, err := cc.CreateResource(ctx, &cloudcontrol.CreateResourceInput{
		TypeName:     aws.String(typeName),
		DesiredState: aws.String(fmt.Sprintf(`{"%s":"vhs-created","Name":"vhs-created"}`, idName)),
	})
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}
	event := created.ProgressEvent
	if event.Operation != cctypes.OperationCreate || event.OperationStatus != cctypes.OperationStatusInProgress {
		t.Fatalf("create event = %v/%v, want CREATE IN_PROGRESS", event.Operation, event.OperationStatus)
	}
	if aws.ToString(event.Identifier) != "vhs-created" || aws.ToString(event.RequestToken) == "" {
		t.Fatalf("create event = %#v, want identifier and request token", event)
	}
	if event.EventTime == nil {
		t.Fatal("create event has no EventTime")
	}
	pollToSuccess(event.RequestToken)
	if ids := listIdentifiers(); len(ids) != baseline+1 || !slices.Contains(ids, "vhs-created") {
		t.Fatalf("post-create list = %v, want %d rows including vhs-created", ids, baseline+1)
	}
	got, err := cc.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String("vhs-created"),
	})
	if err != nil {
		t.Fatalf("GetResource after create: %v", err)
	}
	if props := aws.ToString(got.ResourceDescription.Properties); !strings.Contains(props, "vhs-created") {
		t.Errorf("created detail = %q, want the desired state", props)
	}

	// UPDATE: patch applied to the detail and reflected on re-read.
	target := world.Oracle.Identifiers[0]
	updated, err := cc.UpdateResource(ctx, &cloudcontrol.UpdateResourceInput{
		TypeName:      aws.String(typeName),
		Identifier:    aws.String(target),
		PatchDocument: aws.String(`[{"op":"replace","path":"/Name","value":"vhs-renamed"}]`),
	})
	if err != nil {
		t.Fatalf("UpdateResource: %v", err)
	}
	if updated.ProgressEvent.Operation != cctypes.OperationUpdate {
		t.Fatalf("update event operation = %v, want UPDATE", updated.ProgressEvent.Operation)
	}
	pollToSuccess(updated.ProgressEvent.RequestToken)
	reread, err := cc.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String(target),
	})
	if err != nil {
		t.Fatalf("GetResource after update: %v", err)
	}
	var props map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(reread.ResourceDescription.Properties)), &props); err != nil {
		t.Fatal(err)
	}
	if props["Name"] != "vhs-renamed" {
		t.Errorf("updated Name = %v, want vhs-renamed", props["Name"])
	}

	// DELETE: row and detail vanish; the detail read 404s with the
	// generated exception type.
	deleted, err := cc.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String(target),
	})
	if err != nil {
		t.Fatalf("DeleteResource: %v", err)
	}
	if deleted.ProgressEvent.Operation != cctypes.OperationDelete {
		t.Fatalf("delete event operation = %v, want DELETE", deleted.ProgressEvent.Operation)
	}
	pollToSuccess(deleted.ProgressEvent.RequestToken)
	if ids := listIdentifiers(); slices.Contains(ids, target) {
		t.Errorf("post-delete list still contains %s: %v", target, ids)
	}
	_, err = cc.GetResource(ctx, &cloudcontrol.GetResourceInput{
		TypeName:   aws.String(typeName),
		Identifier: aws.String(target),
	})
	var notFound *cctypes.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		t.Errorf("post-delete GetResource error = %v, want ResourceNotFoundException", err)
	}

	// Unknown tokens 404 with the generated exception type.
	_, err = cc.GetResourceRequestStatus(ctx, &cloudcontrol.GetResourceRequestStatusInput{
		RequestToken: aws.String("no-such-token"),
	})
	var badToken *cctypes.RequestTokenNotFoundException
	if !errors.As(err, &badToken) {
		t.Errorf("unknown token error = %v, want RequestTokenNotFoundException", err)
	}

	// Modeled mutation responses are Matched; the only unmatched calls are
	// the two deliberate not-found probes above.
	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if len(report.UnexpectedServices) != 0 {
		t.Fatalf("unexpected services: %#v", report.UnexpectedServices)
	}
	for _, call := range report.Unmatched {
		if call.Operation != "GetResource" && call.Operation != "GetResourceRequestStatus" {
			t.Errorf("mutation call unmatched: %#v", call)
		}
	}
	for _, key := range []string{
		"cloudcontrol.CreateResource",
		"cloudcontrol.UpdateResource",
		"cloudcontrol.DeleteResource",
		"cloudcontrol.GetResourceRequestStatus",
	} {
		if report.Observed[key] == 0 {
			t.Errorf("call report did not observe %s: %#v", key, report.Observed)
		}
	}
}

func testSchemaPrimaryIdentifier(t *testing.T, world World, typeName string) string {
	t.Helper()
	for _, schema := range world.Schemas {
		if schema.TypeName != typeName {
			continue
		}
		var doc struct {
			PrimaryIdentifier []string `json:"primaryIdentifier"`
		}
		if err := json.Unmarshal([]byte(schema.Schema), &doc); err != nil || len(doc.PrimaryIdentifier) == 0 {
			t.Fatalf("schema for %s has no primary identifier: %v", typeName, err)
		}
		return strings.TrimPrefix(doc.PrimaryIdentifier[0], "/properties/")
	}
	t.Fatalf("no schema for %s", typeName)
	return ""
}

func TestCheckCallsReportsMissingUnexpectedAndUnmatched(t *testing.T) {
	world := World{
		AWSMock: AWSMock{
			AllowedServices: []string{"cloudcontrol"},
			ExpectedCalls:   []ExpectedCall{{Service: "cloudcontrol", Operation: "ListResources", Min: 2}},
		},
	}
	calls := []CallRecord{{
		Service:   "cloudcontrol",
		Operation: "ListResources",
		Matched:   true,
	}, {
		Service:   "s3",
		Operation: "ListBuckets",
		Matched:   false,
	}}
	report := CheckCalls(world, calls)
	if report.Passed() {
		t.Fatal("report passed unexpectedly")
	}
	if len(report.Missing) != 1 || len(report.UnexpectedServices) != 1 || len(report.Unmatched) != 1 {
		t.Fatalf("report = %#v, want missing, unexpected, and unmatched entries", report)
	}
}

func TestLoadCallsReadsJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	if err := os.WriteFile(path, []byte("{\"service\":\"sts\",\"operation\":\"GetCallerIdentity\",\"matched\":true}\n{\"service\":\"cloudcontrol\",\"operation\":\"ListResources\",\"matched\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls, err := LoadCalls(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls length = %d, want 2", len(calls))
	}
}
