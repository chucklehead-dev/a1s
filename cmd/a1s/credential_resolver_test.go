package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func a1sSSOResolverFixture(t *testing.T, creds config.Creds) *contextCredentialResolver {
	t.Helper()
	cfg := config.Config{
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
	idx, issues := cfg.ScopeIndex(nil)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	return newContextCredentialResolver(idx, creds)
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
	challenge, ok := isCredentialChallenge(err)
	if !ok {
		t.Fatalf("ResolveCredential error = %v, want credentialChallengeError", err)
	}
	if challenge.CredentialID != "prod-admin" ||
		challenge.SSORegistrationCredentialID != "sso-prod" ||
		challenge.Kind != credentialChallengeExpiredSSO {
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
	resolver.syncCreds(config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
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
	resolver := newContextCredentialResolver(idx, config.Creds{})
	var gotProfile string
	provider := &comparableCredentialProvider{accessKey: "sdk-key"}
	resolver.sdkConfigLoader = func(_ context.Context, profile string) (aws.Config, error) {
		gotProfile = profile
		return aws.Config{Region: "us-west-2", Credentials: provider}, nil
	}
	stsClient := &fakeAssumeRoleClient{accountID: "123456789012"}
	resolver.stsClientFactory = func(cfg aws.Config) stsAPI {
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
	resolver := newContextCredentialResolver(idx, config.Creds{})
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
	resolver.stsClientFactory = func(aws.Config) stsAPI {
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
	resolver := newContextCredentialResolver(idx, config.Creds{})
	resolver.sdkConfigLoader = func(context.Context, string) (aws.Config, error) {
		return aws.Config{Region: "us-west-2", Credentials: staticProvider("sdk-key")}, nil
	}
	client := &fakeAssumeRoleClient{}
	resolver.stsClientFactory = func(cfg aws.Config) stsAPI {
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
	resolver := newContextCredentialResolver(idx, config.Creds{})
	_, err := resolver.ResolveCredential(context.Background(), "assume")
	challenge, ok := isCredentialChallenge(err)
	if !ok {
		t.Fatalf("ResolveCredential error = %v, want credentialChallengeError", err)
	}
	if challenge.CredentialID != "assume" || challenge.Kind != credentialChallengeMFA {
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
	resolver := newContextCredentialResolver(idx, config.Creds{})
	resolver.sdkConfigLoader = func(context.Context, string) (aws.Config, error) {
		return aws.Config{Region: "us-west-2", Credentials: staticProvider("sdk-key")}, nil
	}
	client := &fakeAssumeRoleClient{}
	resolver.stsClientFactory = func(aws.Config) stsAPI {
		return client
	}
	_, err := resolver.ResolveCredential(context.Background(), "assume")
	challenge, ok := isCredentialChallenge(err)
	if !ok {
		t.Fatalf("ResolveCredential error = %v, want credentialChallengeError", err)
	}
	if err := resolver.submitCredentialChallenge(challenge, "123456"); err != nil {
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
	resolver := newContextCredentialResolver(idx, config.Creds{})
	if _, err := resolver.ResolveCredential(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing credential context error = %v", err)
	}
	if _, err := resolver.ResolveCredential(context.Background(), "invalid"); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("invalid provider error = %v", err)
	}
}
