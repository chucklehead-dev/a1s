package contexts

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"
	"gopkg.in/yaml.v3"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func a1sSSOResolverFixture(t *testing.T, creds config.Creds) *CredentialResolver {
	t.Helper()
	cfg := a1sSSOConfig()
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	return NewCredentialResolver(idx, creds)
}

// a1sSSOConfig is the shared SSO fixture config: one registration credential
// and one role credential bound to it.
func a1sSSOConfig() config.Config {
	return config.Config{
		Credentials: []config.Credential{
			{
				ID:       "sso-prod",
				Alias:    "prod-sso",
				Provider: config.CredentialProviderSSORegistration,
				SSORegistration: &config.SSORegistrationCredentialProvider{
					StartURL: "https://acme.awsapps.com/start",
					Region:   "us-east-1",
				},
			},
			{
				ID:       "prod-admin",
				Alias:    "prod",
				Provider: config.CredentialProviderSSORole,
				SSORole: &config.SSORoleCredentialProvider{
					RegistrationCredentialID: "sso-prod",
					AccountID:                "123456789012",
					AccountName:              "Production",
					RoleName:                 "Admin",
				},
			},
		},
	}
}

func validSSOCreds() config.SSOCreds {
	return config.SSOCreds{
		ClientID:            "client",
		ClientSecret:        "secret",
		RegistrationExpires: time.Now().Add(time.Hour),
		AccessToken:         "access",
		RefreshToken:        "refresh",
		TokenExpires:        time.Now().Add(time.Hour),
	}
}

type comparableCredentialProvider struct {
	accessKey string
}

func (p *comparableCredentialProvider) Retrieve(context.Context) (aws.Credentials, error) {
	return aws.Credentials{AccessKeyID: p.accessKey, SecretAccessKey: "secret", Source: "test"}, nil
}

func TestContextCredentialResolverSSORole(t *testing.T) {
	resolver := a1sSSOResolverFixture(t, config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": validSSOCreds(),
	}})
	got, err := resolver.ResolveCredential(context.Background(), "prod-admin")
	if err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	if got.Provider == nil {
		t.Fatal("Provider is nil")
	}
	if got.Identity.CredentialID != "prod-admin" ||
		got.Identity.Provider != config.CredentialProviderSSORole ||
		got.Identity.AccountID != "123456789012" ||
		got.Identity.AccountName != "Production" ||
		got.Identity.RoleName != "Admin" {
		t.Fatalf("identity = %#v", got.Identity)
	}

	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("second ResolveCredential: %v", err)
	}
	if len(resolver.ssoClients) != 1 {
		t.Fatalf("sso client cache size = %d, want 1", len(resolver.ssoClients))
	}
}

func TestContextCredentialResolverSSORoleChallengesWhenAuthorizationMissing(t *testing.T) {
	resolver := a1sSSOResolverFixture(t, config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": {ClientID: "client", ClientSecret: "secret", RegistrationExpires: time.Now().Add(time.Hour)},
	}})
	_, err := resolver.ResolveCredential(context.Background(), "prod-admin")
	challenge, ok := IsChallenge(err)
	if !ok {
		t.Fatalf("ResolveCredential error = %v, want ChallengeError", err)
	}
	if challenge.CredentialID != "prod-admin" ||
		challenge.SSORegistrationCredentialID != "sso-prod" ||
		challenge.Kind != ChallengeExpiredSSO {
		t.Fatalf("challenge = %#v", challenge)
	}
}

func TestContextCredentialResolverAllowsLazyRefresh(t *testing.T) {
	expiredButRefreshable := validSSOCreds()
	expiredButRefreshable.TokenExpires = time.Now().Add(-time.Hour)
	resolver := a1sSSOResolverFixture(t, config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": expiredButRefreshable,
	}})
	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("expired but refreshable token should resolve to lazy-refresh provider: %v", err)
	}
}

func TestContextCredentialResolverReportsRefreshedSSOCreds(t *testing.T) {
	initial := config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": validSSOCreds(),
	}}
	resolver := a1sSSOResolverFixture(t, initial)
	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	if got := resolver.RefreshedSSOCreds(initial); len(got) != 0 {
		t.Fatalf("RefreshedSSOCreds with no drift = %#v, want empty", got)
	}

	// Simulate the lazy refresh_token grant RoleCredentialsProvider performs
	// on an SDK goroutine: rotated token material on the cached client only.
	newExpiry := time.Now().Add(8 * time.Hour)
	resolver.ssoClients["sso-prod"].SetToken("access-2", "refresh-2", newExpiry)
	refreshed, ok := resolver.RefreshedSSOCreds(initial)["sso-prod"]
	if !ok {
		t.Fatal("RefreshedSSOCreds missing drifted sso-prod entry")
	}
	if refreshed.AccessToken != "access-2" || refreshed.RefreshToken != "refresh-2" || !refreshed.TokenExpires.Equal(newExpiry) {
		t.Fatalf("refreshed creds = %#v", refreshed)
	}
	if refreshed.ClientID != "client" || refreshed.ClientSecret != "secret" {
		t.Fatalf("registration material not carried in snapshot: %#v", refreshed)
	}
}

// Witness for @guarantee SensitiveMaterialIsolation (specs/a1s.allium): every token-rotating refresh persists through the encrypted store.
func TestPersistRefreshedSSOTokensSweepsLazyRefreshToStore(t *testing.T) {
	expired := validSSOCreds()
	expired.TokenExpires = time.Now().Add(-time.Hour)
	c, h := newContextsFixture(a1sSSOConfig(), config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": expired,
	}})
	resolver, ok := c.Runtime.Resolver().(*CredentialResolver)
	if !ok {
		t.Fatal("runtime resolver is not a *CredentialResolver")
	}
	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}

	// Drive the lazy refresh the way RoleCredentialsProvider would: through
	// RetrieveToken on the cached client, against an OIDC fake that rotates
	// the refresh token.
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return &ssooidc.CreateTokenOutput{
			AccessToken:  aws.String("access-2"),
			RefreshToken: aws.String("refresh-2"),
			ExpiresIn:    3600,
		}, nil
	}}
	client := resolver.ssoClients["sso-prod"]
	client.oidc = oidc
	if _, err := client.RetrieveToken(context.Background()); err != nil {
		t.Fatalf("RetrieveToken: %v", err)
	}
	if got := aws.ToString(oidc.lastInput.GrantType); got != "refresh_token" {
		t.Fatalf("grant type = %q, want refresh_token", got)
	}

	c.PersistRefreshedSSOTokens(h)
	if len(h.savedCreds) != 1 {
		t.Fatalf("SaveCreds calls = %d, want 1", len(h.savedCreds))
	}
	saved := h.savedCreds[0].SSORegistrations["sso-prod"]
	if saved.AccessToken != "access-2" || saved.RefreshToken != "refresh-2" {
		t.Fatalf("saved creds = %#v, want rotated token material", saved)
	}
	if got := c.Creds.SSORegistrations["sso-prod"].RefreshToken; got != "refresh-2" {
		t.Fatalf("component creds refresh token = %q, want refresh-2", got)
	}
	// The sweep must not reset the resolver: the refreshed client is the
	// source of the material, and the resolved credential stays cached.
	if resolver.ssoClients["sso-prod"] != client {
		t.Fatal("sweep reset the resolver's client cache")
	}
	if _, ok := resolver.resolved["prod-admin"]; !ok {
		t.Fatal("sweep dropped the resolved credential cache")
	}

	// Drift cleared: a second sweep persists nothing.
	c.PersistRefreshedSSOTokens(h)
	if len(h.savedCreds) != 1 {
		t.Fatalf("SaveCreds calls after second sweep = %d, want 1", len(h.savedCreds))
	}
}

func TestPersistRefreshedSSOTokensRetriesAfterSaveFailure(t *testing.T) {
	c, h := newContextsFixture(a1sSSOConfig(), config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": validSSOCreds(),
	}})
	resolver := c.Runtime.Resolver().(*CredentialResolver)
	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	resolver.ssoClients["sso-prod"].SetToken("access-2", "refresh-2", time.Now().Add(8*time.Hour))

	h.saveCredsErr = errors.New("disk full")
	c.PersistRefreshedSSOTokens(h)
	if got := c.Creds.SSORegistrations["sso-prod"].RefreshToken; got != "refresh" {
		t.Fatalf("creds after failed save = %q, want rollback to refresh", got)
	}
	if h.status == "" || !strings.Contains(h.status, "disk full") {
		t.Fatalf("status after failed save = %q, want disk full warning", h.status)
	}

	h.saveCredsErr = nil
	c.PersistRefreshedSSOTokens(h)
	if got := c.Creds.SSORegistrations["sso-prod"].RefreshToken; got != "refresh-2" {
		t.Fatalf("creds after retry = %q, want refresh-2", got)
	}
}

func TestContextCredentialResolverSyncCredsInvalidatesSSOCaches(t *testing.T) {
	oldCreds := validSSOCreds()
	oldCreds.AccessToken = "old-access"
	resolver := a1sSSOResolverFixture(t, config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": oldCreds,
	}})
	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("initial ResolveCredential: %v", err)
	}
	if got := resolver.ssoClients["sso-prod"].accessToken; got != "old-access" {
		t.Fatalf("initial cached SSO token = %q, want old-access", got)
	}

	newCreds := validSSOCreds()
	newCreds.AccessToken = "new-access"
	resolver.SyncCreds(config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-prod": newCreds,
	}})
	if _, err := resolver.ResolveCredential(context.Background(), "prod-admin"); err != nil {
		t.Fatalf("ResolveCredential after sync: %v", err)
	}
	if got := resolver.ssoClients["sso-prod"].accessToken; got != "new-access" {
		t.Fatalf("cached SSO token after sync = %q, want new-access", got)
	}
}

func TestContextCredentialResolverSDK(t *testing.T) {
	cfg := config.Config{Credentials: []config.Credential{
		{ID: "sdk", Provider: config.CredentialProviderSDKProfile, SDKProfile: &config.SDKProfileCredentialProvider{Profile: "platform"}},
	}}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := NewCredentialResolver(idx, config.Creds{})
	var gotProfile string
	provider := &comparableCredentialProvider{accessKey: "sdk-key"}
	resolver.sdkConfigLoader = func(_ context.Context, profile string) (aws.Config, error) {
		gotProfile = profile
		return aws.Config{Region: "us-west-2", Credentials: provider}, nil
	}
	stsClient := &fakeAssumeRoleClient{accountID: "123456789012"}
	resolver.stsClientFactory = func(cfg aws.Config) STSAPI {
		if cfg.Region != "us-west-2" || cfg.Credentials == nil {
			t.Fatalf("sts config = %#v", cfg)
		}
		return stsClient
	}
	got, err := resolver.ResolveCredential(context.Background(), "sdk")
	if err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	if gotProfile != "platform" {
		t.Fatalf("profile = %q, want platform", gotProfile)
	}
	if got.Provider == nil || got.Config.Credentials == nil || got.Config.Region != "us-west-2" {
		t.Fatalf("sdk resolution = %#v", got)
	}
	if got.Identity.CredentialID != "sdk" || got.Identity.Provider != config.CredentialProviderSDKProfile {
		t.Fatalf("identity = %#v", got.Identity)
	}
	if got.Identity.AccountID != "123456789012" {
		t.Fatalf("identity account = %q, want 123456789012", got.Identity.AccountID)
	}
	if stsClient.identityCalls != 1 {
		t.Fatalf("GetCallerIdentity calls = %d, want 1", stsClient.identityCalls)
	}
	again, err := resolver.ResolveCredential(context.Background(), "sdk")
	if err != nil {
		t.Fatalf("ResolveCredential again: %v", err)
	}
	if again.Provider != got.Provider {
		t.Fatal("SDK provider was not cached")
	}
}

func TestContextCredentialResolverSDKUsesProviderAccountID(t *testing.T) {
	cfg := config.Config{Credentials: []config.Credential{
		{ID: "sdk", Provider: config.CredentialProviderSDKProfile},
	}}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := NewCredentialResolver(idx, config.Creds{})
	resolver.sdkConfigLoader = func(context.Context, string) (aws.Config, error) {
		return aws.Config{Region: "us-west-2", Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{
				AccessKeyID:     "sdk-key",
				SecretAccessKey: "secret",
				Source:          "test",
				AccountID:       "210987654321",
			}, nil
		})}, nil
	}
	stsClient := &fakeAssumeRoleClient{accountID: "123456789012"}
	resolver.stsClientFactory = func(aws.Config) STSAPI {
		return stsClient
	}

	got, err := resolver.ResolveCredential(context.Background(), "sdk")
	if err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	if got.Identity.AccountID != "210987654321" {
		t.Fatalf("identity account = %q, want provider AccountID", got.Identity.AccountID)
	}
	if stsClient.identityCalls != 0 {
		t.Fatalf("GetCallerIdentity calls = %d, want 0", stsClient.identityCalls)
	}
}

func TestContextCredentialResolverSDKHonorsSTSEndpointOverride(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{Seed: 1, DemoStory: testworld.DemoStoryIngest})
	if err != nil {
		t.Fatal(err)
	}
	if err := testworld.Materialize(dir, world); err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(dir, "calls.jsonl")
	srv := httptest.NewServer(testworld.NewMockHandler(world, callsPath))
	t.Cleanup(srv.Close)
	for key, value := range map[string]string{
		"AWS_CONFIG_FILE":                     filepath.Join(dir, "aws", "config"),
		"AWS_SHARED_CREDENTIALS_FILE":         filepath.Join(dir, "aws", "credentials"),
		"AWS_PROFILE":                         "a1s-mock",
		"AWS_SDK_LOAD_CONFIG":                 "1",
		"AWS_EC2_METADATA_DISABLED":           "true",
		"AWS_REGION":                          "us-east-1",
		"AWS_DEFAULT_REGION":                  "us-east-1",
		"AWS_ENDPOINT_URL_STS":                srv.URL,
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS": "false",
	} {
		t.Setenv(key, value)
	}
	var cfg config.Config
	if err := yaml.Unmarshal([]byte(world.Config.ConfigYAML), &cfg); err != nil {
		t.Fatal(err)
	}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := NewCredentialResolver(idx, config.Creds{})

	got, err := resolver.ResolveCredential(context.Background(), "mock-sdk")
	if err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	if got.Identity.AccountID != "111111111111" {
		t.Fatalf("identity account = %q, want mock account", got.Identity.AccountID)
	}
	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].Service != "sts" || calls[0].Operation != "GetCallerIdentity" {
		t.Fatalf("mock calls = %#v, want one sts.GetCallerIdentity", calls)
	}
	if !calls[0].Matched {
		t.Fatalf("STS call was not matched by mock: %#v", calls[0])
	}
}

type fakeAssumeRoleClient struct {
	inputs        []sts.AssumeRoleInput
	identityCalls int
	accountID     string
}

func (c *fakeAssumeRoleClient) AssumeRole(_ context.Context, input *sts.AssumeRoleInput, _ ...func(*sts.Options)) (*sts.AssumeRoleOutput, error) {
	c.inputs = append(c.inputs, *input)
	expires := time.Now().Add(time.Hour)
	return &sts.AssumeRoleOutput{
		Credentials: &ststypes.Credentials{
			AccessKeyId:     aws.String("assume-key"),
			SecretAccessKey: aws.String("assume-secret"),
			SessionToken:    aws.String("assume-token"),
			Expiration:      aws.Time(expires),
		},
	}, nil
}

func (c *fakeAssumeRoleClient) GetCallerIdentity(_ context.Context, _ *sts.GetCallerIdentityInput, _ ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	c.identityCalls++
	accountID := c.accountID
	if accountID == "" {
		accountID = "123456789012"
	}
	return &sts.GetCallerIdentityOutput{Account: aws.String(accountID)}, nil
}

func TestContextCredentialResolverAssumeRole(t *testing.T) {
	cfg := config.Config{Credentials: []config.Credential{
		{ID: "sdk", Provider: config.CredentialProviderSDKProfile},
		{ID: "assume", Provider: config.CredentialProviderAssumeRole, AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: "sdk",
			RoleARN:            "arn:aws:iam::123456789012:role/Admin",
			SessionName:        "a1s-admin",
			ExternalID:         "external",
			Policy:             `{"Version":"2012-10-17","Statement":[]}`,
			SourceIdentity:     "operator",
			Tags:               []config.CredentialTag{{Key: "project", Value: "a1s"}},
			TransitiveTagKeys:  []string{"project"},
			DurationSeconds:    1800,
		}},
	}}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := NewCredentialResolver(idx, config.Creds{})
	resolver.sdkConfigLoader = func(context.Context, string) (aws.Config, error) {
		return aws.Config{Region: "us-west-2", Credentials: staticProvider("sdk-key")}, nil
	}
	client := &fakeAssumeRoleClient{}
	resolver.stsClientFactory = func(cfg aws.Config) STSAPI {
		if cfg.Region != "us-west-2" || cfg.Credentials == nil {
			t.Fatalf("sts config = %#v", cfg)
		}
		return client
	}
	got, err := resolver.ResolveCredential(context.Background(), "assume")
	if err != nil {
		t.Fatalf("ResolveCredential: %v", err)
	}
	if got.Provider == nil || got.Config.Credentials == nil || got.Config.Region != "us-west-2" {
		t.Fatalf("assume resolution = %#v", got)
	}
	if got.Identity.CredentialID != "assume" || got.Identity.Provider != config.CredentialProviderAssumeRole || got.Identity.AccountID != "123456789012" || got.Identity.RoleName != "arn:aws:iam::123456789012:role/Admin" {
		t.Fatalf("identity = %#v", got.Identity)
	}
	if _, err := got.Provider.Retrieve(context.Background()); err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if len(client.inputs) != 1 {
		t.Fatalf("AssumeRole calls = %d, want 1", len(client.inputs))
	}
	in := client.inputs[0]
	if aws.ToString(in.RoleArn) != "arn:aws:iam::123456789012:role/Admin" ||
		aws.ToString(in.RoleSessionName) != "a1s-admin" ||
		aws.ToString(in.ExternalId) != "external" ||
		aws.ToString(in.Policy) != `{"Version":"2012-10-17","Statement":[]}` ||
		aws.ToString(in.SourceIdentity) != "operator" ||
		aws.ToInt32(in.DurationSeconds) != 1800 {
		t.Fatalf("AssumeRole input = %#v", in)
	}
	if len(in.Tags) != 1 || aws.ToString(in.Tags[0].Key) != "project" || aws.ToString(in.Tags[0].Value) != "a1s" {
		t.Fatalf("tags = %#v", in.Tags)
	}
	if len(in.TransitiveTagKeys) != 1 || in.TransitiveTagKeys[0] != "project" {
		t.Fatalf("transitive tag keys = %#v", in.TransitiveTagKeys)
	}

	again, err := resolver.ResolveCredential(context.Background(), "assume")
	if err != nil {
		t.Fatalf("ResolveCredential again: %v", err)
	}
	if again.Provider != got.Provider {
		t.Fatal("assume-role provider was not cached")
	}
}

func TestContextCredentialResolverAssumeRoleMFAChallenge(t *testing.T) {
	cfg := config.Config{Credentials: []config.Credential{
		{ID: "sdk", Provider: config.CredentialProviderSDKProfile},
		{ID: "assume", Provider: config.CredentialProviderAssumeRole, AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: "sdk",
			RoleARN:            "arn:aws:iam::123456789012:role/Admin",
			SerialNumber:       "arn:aws:iam::123456789012:mfa/operator",
		}},
	}}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := NewCredentialResolver(idx, config.Creds{})
	_, err := resolver.ResolveCredential(context.Background(), "assume")
	challenge, ok := IsChallenge(err)
	if !ok {
		t.Fatalf("ResolveCredential error = %v, want ChallengeError", err)
	}
	if challenge.CredentialID != "assume" || challenge.Kind != ChallengeMFA {
		t.Fatalf("challenge = %#v", challenge)
	}
}

func TestContextCredentialResolverAssumeRoleMFASubmission(t *testing.T) {
	cfg := config.Config{Credentials: []config.Credential{
		{ID: "sdk", Provider: config.CredentialProviderSDKProfile},
		{ID: "assume", Provider: config.CredentialProviderAssumeRole, AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: "sdk",
			RoleARN:            "arn:aws:iam::123456789012:role/Admin",
			SerialNumber:       "arn:aws:iam::123456789012:mfa/operator",
		}},
	}}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	resolver := NewCredentialResolver(idx, config.Creds{})
	resolver.sdkConfigLoader = func(context.Context, string) (aws.Config, error) {
		return aws.Config{Region: "us-west-2", Credentials: staticProvider("sdk-key")}, nil
	}
	client := &fakeAssumeRoleClient{}
	resolver.stsClientFactory = func(aws.Config) STSAPI {
		return client
	}
	_, err := resolver.ResolveCredential(context.Background(), "assume")
	challenge, ok := IsChallenge(err)
	if !ok {
		t.Fatalf("ResolveCredential error = %v, want ChallengeError", err)
	}
	if err := resolver.SubmitChallenge(challenge, "123456"); err != nil {
		t.Fatalf("submitCredentialChallenge: %v", err)
	}
	got, err := resolver.ResolveCredential(context.Background(), "assume")
	if err != nil {
		t.Fatalf("ResolveCredential after MFA submit: %v", err)
	}
	if _, err := got.Provider.Retrieve(context.Background()); err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if len(client.inputs) != 1 {
		t.Fatalf("AssumeRole calls = %d, want 1", len(client.inputs))
	}
	in := client.inputs[0]
	if aws.ToString(in.SerialNumber) != "arn:aws:iam::123456789012:mfa/operator" || aws.ToString(in.TokenCode) != "123456" {
		t.Fatalf("MFA AssumeRole input = %#v", in)
	}
	if _, ok := resolver.mfaTokenCodes["assume"]; ok {
		t.Fatal("MFA token code should be consumed after resolver builds the provider")
	}
}

func TestContextCredentialResolverExplicitFailures(t *testing.T) {
	cfg := config.Config{Credentials: []config.Credential{{ID: "invalid", Provider: "bogus"}}}
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) == 0 {
		t.Fatal("invalid provider should produce config issue")
	}
	resolver := NewCredentialResolver(idx, config.Creds{})
	if _, err := resolver.ResolveCredential(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing credential context error = %v", err)
	}
	if _, err := resolver.ResolveCredential(context.Background(), "invalid"); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("invalid provider error = %v", err)
	}
}
