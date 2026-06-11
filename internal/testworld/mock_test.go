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
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/account"
	accounttypes "github.com/aws/aws-sdk-go-v2/service/account/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	cctypes "github.com/aws/aws-sdk-go-v2/service/cloudcontrol/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/sso/types"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"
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
		ClientName: aws.String("A1s CLI"),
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

// TestMockServerModelsProvisioningVariants proves the REAL generated
// cloudformation.Client decodes the non-default provisioning behaviors —
// IMMUTABLE, NON_PROVISIONABLE (as the generated ProvisioningType enums, in
// both ListTypes summaries and DescribeType) — and a schema-less type whose
// DescribeType carries no Schema document.
func TestMockServerModelsProvisioningVariants(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 9, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t), ProvisioningVariants: true})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)
	ctx := context.Background()
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	cfn := cloudformation.New(cloudformation.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})

	describe := func(typeName string) *cloudformation.DescribeTypeOutput {
		t.Helper()
		out, err := cfn.DescribeType(ctx, &cloudformation.DescribeTypeInput{TypeName: aws.String(typeName)})
		if err != nil {
			t.Fatalf("DescribeType(%s): %v", typeName, err)
		}
		return out
	}

	immutable := describe(world.Schemas[1].TypeName)
	if immutable.ProvisioningType != cftypes.ProvisioningTypeImmutable {
		t.Errorf("provisioning = %v, want IMMUTABLE", immutable.ProvisioningType)
	}
	if aws.ToString(immutable.Schema) == "" {
		t.Errorf("IMMUTABLE type %s lost its schema", world.Schemas[1].TypeName)
	}

	nonProvisionable := describe(world.Schemas[2].TypeName)
	if nonProvisionable.ProvisioningType != cftypes.ProvisioningTypeNonProvisionable {
		t.Errorf("provisioning = %v, want NON_PROVISIONABLE", nonProvisionable.ProvisioningType)
	}

	schemaless := describe(SchemalessTypeName)
	if schemaless.Schema != nil {
		t.Errorf("schema-less DescribeType schema = %q, want none", aws.ToString(schemaless.Schema))
	}
	if schemaless.ProvisioningType != cftypes.ProvisioningTypeFullyMutable {
		t.Errorf("schema-less provisioning = %v, want FULLY_MUTABLE", schemaless.ProvisioningType)
	}

	typesOut, err := cfn.ListTypes(ctx, &cloudformation.ListTypesInput{})
	if err != nil {
		t.Fatalf("ListTypes: %v", err)
	}
	if len(typesOut.TypeSummaries) != len(world.ResourceTypes) {
		t.Fatalf("type summaries = %d, want %d", len(typesOut.TypeSummaries), len(world.ResourceTypes))
	}
	// TypeSummary carries no ProvisioningType member, so DescribeType above is
	// the provisioning decode proof; the summaries must simply cover every
	// world type, schema-less included.
	seen := map[string]bool{}
	for _, summary := range typesOut.TypeSummaries {
		seen[aws.ToString(summary.TypeName)] = true
	}
	for _, rt := range world.ResourceTypes {
		if !seen[rt.TypeName] {
			t.Errorf("ListTypes summaries missing %s", rt.TypeName)
		}
	}

	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range calls {
		if !call.Matched {
			t.Errorf("provisioning-variant call must be matched: %#v", call)
		}
	}
}

// TestMockServerShapesSSOAuthErrors proves World.Errors fixtures shape
// sso-oidc and sso portal auth failures as the GENERATED typed errors on the
// wire — the real clients' errors.As round-trips are the fidelity gate — and
// that Times-bounded (one-shot) fixtures stop firing once consumed.
func TestMockServerShapesSSOAuthErrors(t *testing.T) {
	ctx := context.Background()
	newClients := func(t *testing.T, errs ...MockError) (*ssooidc.Client, *sso.Client, string) {
		t.Helper()
		world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
		if err != nil {
			t.Fatal(err)
		}
		world.Errors = append(world.Errors, errs...)
		callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
		server := httptest.NewServer(NewMockHandler(world, callsPath))
		t.Cleanup(server.Close)
		oidc := ssooidc.New(ssooidc.Options{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, BaseEndpoint: aws.String(server.URL)})
		portal := sso.New(sso.Options{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, BaseEndpoint: aws.String(server.URL)})
		return oidc, portal, callsPath
	}
	createToken := func(oidc *ssooidc.Client) (*ssooidc.CreateTokenOutput, error) {
		return oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
			ClientId:     aws.String("mock-client"),
			ClientSecret: aws.String("mock-client-secret"),
			GrantType:    aws.String("urn:ietf:params:oauth:grant-type:device_code"),
			DeviceCode:   aws.String("mock-device-code"),
		})
	}
	assertMatchedCalls := func(t *testing.T, callsPath string) {
		t.Helper()
		calls, err := LoadCalls(callsPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range calls {
			if !call.Matched {
				t.Errorf("fixture-shaped call must be matched: %#v", call)
			}
		}
	}

	t.Run("expired token is permanent", func(t *testing.T) {
		oidc, _, callsPath := newClients(t, MockError{
			Service:   "ssooidc",
			Operation: "CreateToken",
			Code:      "ExpiredTokenException",
			Message:   "mock token expired",
			Status:    400,
		})
		for attempt := 1; attempt <= 2; attempt++ {
			_, err := createToken(oidc)
			var expired *ssooidctypes.ExpiredTokenException
			if !errors.As(err, &expired) {
				t.Fatalf("attempt %d error = %v, want ExpiredTokenException", attempt, err)
			}
			if aws.ToString(expired.Error_) != "expired_token" {
				t.Errorf("error member = %q, want expired_token", aws.ToString(expired.Error_))
			}
			if aws.ToString(expired.Error_description) != "mock token expired" {
				t.Errorf("error_description = %q, want the fixture message", aws.ToString(expired.Error_description))
			}
		}
		assertMatchedCalls(t, callsPath)
	})

	t.Run("invalid grant honors one-shot Times", func(t *testing.T) {
		oidc, _, callsPath := newClients(t, MockError{
			Service:   "ssooidc",
			Operation: "CreateToken",
			Code:      "InvalidGrantException",
			Message:   "mock grant rejected once",
			Status:    400,
			Times:     1,
		})
		_, err := createToken(oidc)
		var invalidGrant *ssooidctypes.InvalidGrantException
		if !errors.As(err, &invalidGrant) {
			t.Fatalf("first CreateToken error = %v, want InvalidGrantException", err)
		}
		if aws.ToString(invalidGrant.Error_) != "invalid_grant" {
			t.Errorf("error member = %q, want invalid_grant", aws.ToString(invalidGrant.Error_))
		}
		token, err := createToken(oidc)
		if err != nil {
			t.Fatalf("second CreateToken must succeed after the one-shot fixture: %v", err)
		}
		if aws.ToString(token.AccessToken) == "" {
			t.Fatalf("second CreateToken returned no access token: %#v", token)
		}
		assertMatchedCalls(t, callsPath)
	})

	t.Run("unauthorized role listing", func(t *testing.T) {
		oidc, portal, callsPath := newClients(t, MockError{
			Service:   "sso",
			Operation: "ListAccountRoles",
			Code:      "UnauthorizedException",
			Message:   "mock bearer token rejected",
			Status:    401,
		})
		token, err := createToken(oidc)
		if err != nil {
			t.Fatalf("CreateToken: %v", err)
		}
		accounts, err := portal.ListAccounts(ctx, &sso.ListAccountsInput{AccessToken: token.AccessToken})
		if err != nil {
			t.Fatalf("ListAccounts must stay healthy: %v", err)
		}
		_, err = portal.ListAccountRoles(ctx, &sso.ListAccountRolesInput{
			AccessToken: token.AccessToken,
			AccountId:   accounts.AccountList[0].AccountId,
		})
		var unauthorized *ssotypes.UnauthorizedException
		if !errors.As(err, &unauthorized) {
			t.Fatalf("ListAccountRoles error = %v, want UnauthorizedException", err)
		}
		if unauthorized.ErrorMessage() != "mock bearer token rejected" {
			t.Errorf("message = %q, want the fixture message", unauthorized.ErrorMessage())
		}
		assertMatchedCalls(t, callsPath)
	})
}

// TestMockServerPaginatesSSOListings proves the SSOPageSize world knob pages
// the portal listings with NextToken chaining: the REAL generated sso
// paginators iterate the mock to completion, every page honors the knob's
// size, and nothing is dropped or invented.
func TestMockServerPaginatesSSOListings(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	world.SSOPageSize = 2
	for i := 2; i <= 5; i++ {
		world.Accounts = append(world.Accounts, Account{
			ID:   fmt.Sprintf("%012d", 222222222200+i),
			Name: fmt.Sprintf("Mock%d", i),
		})
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)
	ctx := context.Background()

	oidc := ssooidc.New(ssooidc.Options{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, BaseEndpoint: aws.String(server.URL)})
	token, err := oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     aws.String("mock-client"),
		ClientSecret: aws.String("mock-client-secret"),
		GrantType:    aws.String("urn:ietf:params:oauth:grant-type:device_code"),
		DeviceCode:   aws.String("mock-device-code"),
	})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	portal := sso.New(sso.Options{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, BaseEndpoint: aws.String(server.URL)})

	accountPager := sso.NewListAccountsPaginator(portal, &sso.ListAccountsInput{AccessToken: token.AccessToken})
	var gotAccounts []string
	accountPages := 0
	for accountPager.HasMorePages() {
		out, err := accountPager.NextPage(ctx)
		if err != nil {
			t.Fatalf("ListAccounts page %d: %v", accountPages+1, err)
		}
		if len(out.AccountList) == 0 || len(out.AccountList) > world.SSOPageSize {
			t.Fatalf("page %d holds %d accounts, want 1..%d", accountPages+1, len(out.AccountList), world.SSOPageSize)
		}
		accountPages++
		for _, info := range out.AccountList {
			gotAccounts = append(gotAccounts, aws.ToString(info.AccountId))
		}
	}
	if accountPages != 3 {
		t.Errorf("account pages = %d, want 3 (5 accounts at size 2)", accountPages)
	}
	wantAccounts := make([]string, 0, len(world.Accounts))
	for _, account := range world.Accounts {
		wantAccounts = append(wantAccounts, account.ID)
	}
	if !slices.Equal(gotAccounts, wantAccounts) {
		t.Errorf("paginated accounts = %v, want %v", gotAccounts, wantAccounts)
	}

	rolePager := sso.NewListAccountRolesPaginator(portal, &sso.ListAccountRolesInput{
		AccessToken: token.AccessToken,
		AccountId:   aws.String(world.Accounts[0].ID),
	})
	var gotRoles []string
	rolePages := 0
	for rolePager.HasMorePages() {
		out, err := rolePager.NextPage(ctx)
		if err != nil {
			t.Fatalf("ListAccountRoles page %d: %v", rolePages+1, err)
		}
		if len(out.RoleList) == 0 || len(out.RoleList) > world.SSOPageSize {
			t.Fatalf("role page %d holds %d roles, want 1..%d", rolePages+1, len(out.RoleList), world.SSOPageSize)
		}
		rolePages++
		for _, role := range out.RoleList {
			gotRoles = append(gotRoles, aws.ToString(role.RoleName))
		}
	}
	if rolePages != 2 {
		t.Errorf("role pages = %d, want 2 (3 roles at size 2)", rolePages)
	}
	if !slices.Equal(gotRoles, ssoMockRoleNames) {
		t.Errorf("paginated roles = %v, want %v", gotRoles, ssoMockRoleNames)
	}

	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if len(report.Unmatched) != 0 || len(report.UnexpectedServices) != 0 {
		t.Fatalf("paginated SSO calls must be matched and allowed: %#v", report)
	}
	if report.Observed["sso.ListAccounts"] != 3 || report.Observed["sso.ListAccountRoles"] != 2 {
		t.Errorf("observed = %#v, want 3 ListAccounts and 2 ListAccountRoles", report.Observed)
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

// TestMockServerShapesMutationStatusPolling proves the World.Mutation knob
// through the REAL generated cloudcontrol.Client: InProgressPolls holds the
// shaped number of IN_PROGRESS polls before SUCCESS, and a MutationFailure
// terminates FAILED with the typed HandlerErrorCode and StatusMessage while
// leaving the world's rows untouched.
func TestMockServerShapesMutationStatusPolling(t *testing.T) {
	ctx := context.Background()
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	newWorld := func(t *testing.T, shaping *MutationShaping) (World, *cloudcontrol.Client) {
		t.Helper()
		world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileMutationCancel, CorpusDir: writeMiniCorpus(t)})
		if err != nil {
			t.Fatal(err)
		}
		world.Mutation = shaping
		server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
		t.Cleanup(server.Close)
		cc := cloudcontrol.New(cloudcontrol.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
		return world, cc
	}
	poll := func(t *testing.T, cc *cloudcontrol.Client, token *string) cctypes.ProgressEvent {
		t.Helper()
		out, err := cc.GetResourceRequestStatus(ctx, &cloudcontrol.GetResourceRequestStatusInput{RequestToken: token})
		if err != nil {
			t.Fatalf("GetResourceRequestStatus: %v", err)
		}
		return *out.ProgressEvent
	}

	t.Run("in-progress polls before success", func(t *testing.T) {
		world, cc := newWorld(t, &MutationShaping{InProgressPolls: 2})
		typeName := world.Oracle.ActiveType
		idName := testSchemaPrimaryIdentifier(t, world, typeName)
		created, err := cc.CreateResource(ctx, &cloudcontrol.CreateResourceInput{
			TypeName:     aws.String(typeName),
			DesiredState: aws.String(fmt.Sprintf(`{"%s":"poll-shaped","Name":"poll-shaped"}`, idName)),
		})
		if err != nil {
			t.Fatalf("CreateResource: %v", err)
		}
		token := created.ProgressEvent.RequestToken
		for i := 1; i <= 2; i++ {
			if event := poll(t, cc, token); event.OperationStatus != cctypes.OperationStatusInProgress {
				t.Fatalf("poll %d status = %v, want IN_PROGRESS", i, event.OperationStatus)
			}
		}
		final := poll(t, cc, token)
		if final.OperationStatus != cctypes.OperationStatusSuccess {
			t.Fatalf("terminal poll status = %v, want SUCCESS", final.OperationStatus)
		}
		if aws.ToString(final.Identifier) != "poll-shaped" {
			t.Errorf("terminal identifier = %q, want poll-shaped", aws.ToString(final.Identifier))
		}
	})

	t.Run("failure terminates FAILED and leaves rows untouched", func(t *testing.T) {
		world, cc := newWorld(t, &MutationShaping{
			InProgressPolls: 1,
			Failures: []MutationFailure{{
				Operation: string(cctypes.OperationDelete),
				ErrorCode: string(cctypes.HandlerErrorCodeGeneralServiceException),
				Message:   "mock handler refused the delete",
			}},
		})
		typeName := world.Oracle.ActiveType
		target := world.Oracle.Identifiers[0]
		deleted, err := cc.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
			TypeName:   aws.String(typeName),
			Identifier: aws.String(target),
		})
		if err != nil {
			t.Fatalf("DeleteResource: %v", err)
		}
		if deleted.ProgressEvent.OperationStatus != cctypes.OperationStatusInProgress {
			t.Fatalf("accept status = %v, want IN_PROGRESS", deleted.ProgressEvent.OperationStatus)
		}
		token := deleted.ProgressEvent.RequestToken
		if event := poll(t, cc, token); event.OperationStatus != cctypes.OperationStatusInProgress {
			t.Fatalf("first poll status = %v, want IN_PROGRESS", event.OperationStatus)
		}
		final := poll(t, cc, token)
		if final.OperationStatus != cctypes.OperationStatusFailed {
			t.Fatalf("terminal poll status = %v, want FAILED", final.OperationStatus)
		}
		if final.ErrorCode != cctypes.HandlerErrorCodeGeneralServiceException {
			t.Errorf("error code = %v, want GeneralServiceException", final.ErrorCode)
		}
		if aws.ToString(final.StatusMessage) != "mock handler refused the delete" {
			t.Errorf("status message = %q, want the shaped message", aws.ToString(final.StatusMessage))
		}
		// The failed delete must not have removed the row.
		got, err := cc.GetResource(ctx, &cloudcontrol.GetResourceInput{
			TypeName:   aws.String(typeName),
			Identifier: aws.String(target),
		})
		if err != nil {
			t.Fatalf("GetResource after failed delete: %v", err)
		}
		if aws.ToString(got.ResourceDescription.Identifier) != target {
			t.Errorf("surviving identifier = %q, want %s", aws.ToString(got.ResourceDescription.Identifier), target)
		}
		listOut, err := cc.ListResources(ctx, &cloudcontrol.ListResourcesInput{TypeName: aws.String(typeName)})
		if err != nil {
			t.Fatalf("ListResources after failed delete: %v", err)
		}
		var present bool
		for _, rd := range listOut.ResourceDescriptions {
			if aws.ToString(rd.Identifier) == target {
				present = true
			}
		}
		if !present {
			t.Errorf("failed delete removed %s from the listing", target)
		}
	})

	t.Run("failure matches only its operation", func(t *testing.T) {
		world, cc := newWorld(t, &MutationShaping{
			Failures: []MutationFailure{{
				Operation: string(cctypes.OperationUpdate),
				ErrorCode: string(cctypes.HandlerErrorCodeNotUpdatable),
				Message:   "mock type is not updatable",
			}},
		})
		typeName := world.Oracle.ActiveType
		target := world.Oracle.Identifiers[0]
		// UPDATE is shaped to fail…
		updated, err := cc.UpdateResource(ctx, &cloudcontrol.UpdateResourceInput{
			TypeName:      aws.String(typeName),
			Identifier:    aws.String(target),
			PatchDocument: aws.String(`[{"op":"replace","path":"/Name","value":"renamed"}]`),
		})
		if err != nil {
			t.Fatalf("UpdateResource: %v", err)
		}
		final := poll(t, cc, updated.ProgressEvent.RequestToken)
		if final.OperationStatus != cctypes.OperationStatusFailed || final.ErrorCode != cctypes.HandlerErrorCodeNotUpdatable {
			t.Fatalf("update terminal = %v/%v, want FAILED NotUpdatable", final.OperationStatus, final.ErrorCode)
		}
		// …while DELETE still succeeds untouched.
		deleted, err := cc.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
			TypeName:   aws.String(typeName),
			Identifier: aws.String(target),
		})
		if err != nil {
			t.Fatalf("DeleteResource: %v", err)
		}
		if event := poll(t, cc, deleted.ProgressEvent.RequestToken); event.OperationStatus != cctypes.OperationStatusSuccess {
			t.Fatalf("delete terminal = %v, want SUCCESS", event.OperationStatus)
		}
	})
}

// TestMockServerHandlesConcurrentMutations hammers the mock with parallel
// deletes and listings through the real client — the app's delete batch
// issues mutations concurrently, and an unguarded full-World copy in the
// request path raced with the copy-on-write row rewrites (caught by the
// integration tier; this is the package-level -race regression guard).
func TestMockServerHandlesConcurrentMutations(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileMutationCancel, RowsPerType: 8, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	ctx := context.Background()
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	cc := cloudcontrol.New(cloudcontrol.Options{Region: "us-east-1", Credentials: creds, BaseEndpoint: aws.String(server.URL)})
	typeName := world.Oracle.ActiveType

	var wg sync.WaitGroup
	errs := make(chan error, 2*len(world.Oracle.Identifiers))
	for _, id := range world.Oracle.Identifiers {
		wg.Add(2)
		go func() {
			defer wg.Done()
			out, err := cc.DeleteResource(ctx, &cloudcontrol.DeleteResourceInput{
				TypeName:   aws.String(typeName),
				Identifier: aws.String(id),
			})
			if err != nil {
				errs <- fmt.Errorf("delete %s: %w", id, err)
				return
			}
			if _, err := cc.GetResourceRequestStatus(ctx, &cloudcontrol.GetResourceRequestStatusInput{
				RequestToken: out.ProgressEvent.RequestToken,
			}); err != nil {
				errs <- fmt.Errorf("poll %s: %w", id, err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := cc.ListResources(ctx, &cloudcontrol.ListResourcesInput{TypeName: aws.String(typeName)}); err != nil {
				errs <- fmt.Errorf("list during delete of %s: %w", id, err)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	out, err := cc.ListResources(ctx, &cloudcontrol.ListResourcesInput{TypeName: aws.String(typeName)})
	if err != nil {
		t.Fatalf("final ListResources: %v", err)
	}
	if len(out.ResourceDescriptions) != 0 {
		t.Errorf("%d rows survived the concurrent deletes, want 0", len(out.ResourceDescriptions))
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

// TestMockServerModelsAccountListRegions drives the REAL generated
// account.Client against the mock — the round-trip through the SDK's restJson1
// deserializer is what proves the wire shape (PascalCase keys, RegionOptStatus
// enum) matches the smithy model. It exercises:
//   - default call (no MaxResults, no NextToken): all fixture regions returned
//   - paginated call (MaxResults 3): verifies NextToken chaining via the
//     generated paginator until the full set is collected
//   - world-specific regions are merged into the fixture list
//   - "account" appears as an allowed service in the call report
func TestMockServerModelsAccountListRegions(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 5, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(t.TempDir(), "calls.jsonl")
	server := httptest.NewServer(NewMockHandler(world, callsPath))
	t.Cleanup(server.Close)
	ctx := context.Background()
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")

	acctClient := account.New(account.Options{
		Region:       "us-east-1",
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})

	// Default call: all fixture regions in one page.
	out, err := acctClient.ListRegions(ctx, &account.ListRegionsInput{})
	if err != nil {
		t.Fatalf("ListRegions: %v", err)
	}
	if len(out.Regions) < len(accountFixtureRegions) {
		t.Fatalf("region count = %d, want at least %d fixture regions", len(out.Regions), len(accountFixtureRegions))
	}
	if out.NextToken != nil {
		t.Errorf("unexpected NextToken on full-page response: %q", aws.ToString(out.NextToken))
	}
	// Verify every returned region has a non-empty name and a recognized
	// OptStatus (decoded through the generated enum type — that decode is the
	// smithy-fidelity proof).
	for _, r := range out.Regions {
		if aws.ToString(r.RegionName) == "" {
			t.Error("region with empty RegionName in ListRegions output")
		}
		switch r.RegionOptStatus {
		case accounttypes.RegionOptStatusEnabled,
			accounttypes.RegionOptStatusEnabledByDefault,
			accounttypes.RegionOptStatusEnabling,
			accounttypes.RegionOptStatusDisabling,
			accounttypes.RegionOptStatusDisabled:
		default:
			t.Errorf("unrecognized RegionOptStatus %q for region %s", r.RegionOptStatus, aws.ToString(r.RegionName))
		}
	}

	// Paginated call via the generated paginator (MaxResults 3 forces chaining).
	pager := account.NewListRegionsPaginator(acctClient, &account.ListRegionsInput{
		MaxResults: aws.Int32(3),
	})
	var pagedRegions []string
	pages := 0
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			t.Fatalf("ListRegions page %d: %v", pages+1, err)
		}
		if len(page.Regions) == 0 || len(page.Regions) > 3 {
			t.Fatalf("page %d holds %d regions, want 1..3", pages+1, len(page.Regions))
		}
		pages++
		for _, r := range page.Regions {
			pagedRegions = append(pagedRegions, aws.ToString(r.RegionName))
		}
	}
	if pages < 2 {
		t.Errorf("paginated ListRegions produced %d pages, want >= 2 (8 fixtures at size 3)", pages)
	}
	// Every fixture region must appear in the paginated output.
	seen := map[string]bool{}
	for _, name := range pagedRegions {
		seen[name] = true
	}
	for _, name := range accountFixtureRegions {
		if !seen[name] {
			t.Errorf("fixture region %q missing from paginated output", name)
		}
	}

	calls, err := LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	report := CheckCalls(world, calls)
	if len(report.UnexpectedServices) != 0 {
		t.Fatalf("unexpected services: %v", report.UnexpectedServices)
	}
	if report.Observed["account.ListRegions"] == 0 {
		t.Errorf("call report did not observe account.ListRegions: %v", report.Observed)
	}
	for _, call := range report.Unmatched {
		if call.Service == "account" {
			t.Errorf("account.ListRegions call must be matched: %#v", call)
		}
	}
}

// TestApplyJSONPatchArrayAddressing covers the RFC 6902 array subset the bulk
// tag editor emits against list-shaped Tags: indexed replace into an element,
// "-" append, indexed remove (including the last element), plus the bounds
// and shape errors. Object behaviour (lenient replace-as-add) is regression-
// pinned alongside.
func TestApplyJSONPatchArrayAddressing(t *testing.T) {
	tags := `{"Id":"i-1","Tags":[{"Key":"Name","Value":"web"},{"Key":"Env","Value":"dev"}]}`
	cases := []struct {
		name  string
		doc   string
		patch string
		want  string // compact JSON after normalization
		fails bool
	}{
		{
			name:  "replace element value",
			doc:   tags,
			patch: `[{"op":"replace","path":"/Tags/1/Value","value":"prod"}]`,
			want:  `{"Id":"i-1","Tags":[{"Key":"Name","Value":"web"},{"Key":"Env","Value":"prod"}]}`,
		},
		{
			name:  "append element",
			doc:   tags,
			patch: `[{"op":"add","path":"/Tags/-","value":{"Key":"Team","Value":"blue"}}]`,
			want:  `{"Id":"i-1","Tags":[{"Key":"Name","Value":"web"},{"Key":"Env","Value":"dev"},{"Key":"Team","Value":"blue"}]}`,
		},
		{
			name:  "insert at index shifts right",
			doc:   tags,
			patch: `[{"op":"add","path":"/Tags/0","value":{"Key":"A","Value":"a"}}]`,
			want:  `{"Id":"i-1","Tags":[{"Key":"A","Value":"a"},{"Key":"Name","Value":"web"},{"Key":"Env","Value":"dev"}]}`,
		},
		{
			name:  "remove element",
			doc:   tags,
			patch: `[{"op":"remove","path":"/Tags/0"}]`,
			want:  `{"Id":"i-1","Tags":[{"Key":"Env","Value":"dev"}]}`,
		},
		{
			name:  "remove last element leaves empty list",
			doc:   `{"Id":"i-1","Tags":[{"Key":"Name","Value":"web"}]}`,
			patch: `[{"op":"remove","path":"/Tags/0"}]`,
			want:  `{"Id":"i-1","Tags":[]}`,
		},
		{
			name:  "descending multi-remove",
			doc:   tags,
			patch: `[{"op":"remove","path":"/Tags/1"},{"op":"remove","path":"/Tags/0"}]`,
			want:  `{"Id":"i-1","Tags":[]}`,
		},
		{
			name:  "add object member to map-shaped tags",
			doc:   `{"Id":"i-1","Tags":{"Env":"dev"}}`,
			patch: `[{"op":"add","path":"/Tags/Team","value":"blue"}]`,
			want:  `{"Id":"i-1","Tags":{"Env":"dev","Team":"blue"}}`,
		},
		{
			name:  "escaped key with slash",
			doc:   `{"Id":"i-1","Tags":{"a/b":"x"}}`,
			patch: `[{"op":"remove","path":"/Tags/a~1b"}]`,
			want:  `{"Id":"i-1","Tags":{}}`,
		},
		{
			name:  "add absent tags container",
			doc:   `{"Id":"i-1"}`,
			patch: `[{"op":"add","path":"/Tags","value":[{"Key":"Team","Value":"blue"}]}]`,
			want:  `{"Id":"i-1","Tags":[{"Key":"Team","Value":"blue"}]}`,
		},
		{
			name:  "index out of bounds",
			doc:   tags,
			patch: `[{"op":"replace","path":"/Tags/9/Value","value":"x"}]`,
			fails: true,
		},
		{
			name:  "append only valid for add",
			doc:   tags,
			patch: `[{"op":"remove","path":"/Tags/-"}]`,
			fails: true,
		},
		{
			name:  "segment through scalar",
			doc:   `{"Id":"i-1"}`,
			patch: `[{"op":"replace","path":"/Id/0","value":"x"}]`,
			fails: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ApplyJSONPatch(tc.doc, tc.patch)
			if tc.fails {
				if err == nil {
					t.Fatalf("ApplyJSONPatch succeeded with %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ApplyJSONPatch: %v", err)
			}
			var gotDoc, wantDoc any
			if err := json.Unmarshal([]byte(got), &gotDoc); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.want), &wantDoc); err != nil {
				t.Fatal(err)
			}
			gotJSON, _ := json.Marshal(gotDoc)
			wantJSON, _ := json.Marshal(wantDoc)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("patched doc = %s, want %s", gotJSON, wantJSON)
			}
		})
	}
}
