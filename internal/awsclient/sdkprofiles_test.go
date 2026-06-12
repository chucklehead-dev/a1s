package awsclient

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
)

// writeFixture writes content under dir and returns its path.
func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const fixtureConfig = `# shared config fixture
[default]
region = us-east-1
aws_access_key_id = AKIA0000000000EXAMPLE
aws_secret_access_key = fixture-secret

[profile sso-modern]
sso_session = corp
sso_account_id = 111111111111
sso_role_name = Admin
region = us-west-2

[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = us-east-1

[profile chain]
role_arn = arn:aws:iam::111111111111:role/Admin
source_profile = default

[profile broken]
role_arn = arn:aws:iam::111111111111:role/Ghost
source_profile = does-not-exist

[services local]
s3 =
  endpoint_url = http://localhost:9000

[no-prefix-ignored]
region = eu-west-1
`

const fixtureCredentials = `[default]
aws_access_key_id = AKIA0000000000EXAMPLE
aws_secret_access_key = fixture-secret

[creds-only]
aws_access_key_id = AKIA0000000000EXAMPLE
aws_secret_access_key = fixture-secret
`

// TestDiscoverSDKProfiles_FixtureFiles covers the full discovery pass: config
// order first, credentials-only profiles appended, sso-session/services and
// unprefixed config sections excluded, kinds and regions enriched, and a
// profile that fails to load (assume-role with a missing source) still listed
// with blank enrichment.
func TestDiscoverSDKProfiles_FixtureFiles(t *testing.T) {
	dir := t.TempDir()
	configFile := writeFixture(t, dir, "config", fixtureConfig)
	credentialsFile := writeFixture(t, dir, "credentials", fixtureCredentials)

	got := DiscoverSDKProfiles(context.Background(), configFile, credentialsFile)
	want := []SDKProfile{
		{Name: "default", Kind: "static", Region: "us-east-1"},
		{Name: "sso-modern", Kind: "sso", Region: "us-west-2"},
		{Name: "chain", Kind: "assume-role"},
		{Name: "broken"}, // load fails (missing source profile): blank enrichment
		{Name: "creds-only", Kind: "static"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DiscoverSDKProfiles = %#v, want %#v", got, want)
	}
}

func TestDiscoverSDKProfiles_SingleFile(t *testing.T) {
	dir := t.TempDir()
	configFile := writeFixture(t, dir, "config", fixtureConfig)
	credentialsFile := writeFixture(t, dir, "credentials", fixtureCredentials)
	missing := filepath.Join(dir, "nope")

	t.Run("config_only", func(t *testing.T) {
		got := DiscoverSDKProfiles(context.Background(), configFile, missing)
		names := profileNames(got)
		want := []string{"default", "sso-modern", "chain", "broken"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
	})
	t.Run("credentials_only", func(t *testing.T) {
		got := DiscoverSDKProfiles(context.Background(), missing, credentialsFile)
		names := profileNames(got)
		want := []string{"default", "creds-only"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		// Static keys live in the credentials file, so enrichment still works.
		if got[1].Kind != "static" {
			t.Fatalf("creds-only kind = %q, want static", got[1].Kind)
		}
	})
	t.Run("both_missing", func(t *testing.T) {
		if got := DiscoverSDKProfiles(context.Background(), missing, missing); got != nil {
			t.Fatalf("DiscoverSDKProfiles = %#v, want nil", got)
		}
	})
	t.Run("empty_paths", func(t *testing.T) {
		if got := DiscoverSDKProfiles(context.Background(), "", ""); got != nil {
			t.Fatalf("DiscoverSDKProfiles = %#v, want nil", got)
		}
	})
}

func profileNames(profiles []SDKProfile) []string {
	names := make([]string, 0, len(profiles))
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	return names
}

func TestSharedConfigFilePaths(t *testing.T) {
	cases := []struct {
		name            string
		env             map[string]string
		wantConfig      string
		wantCredentials string
	}{
		{
			name:            "defaults",
			env:             nil,
			wantConfig:      awsconfig.DefaultSharedConfigFilename(),
			wantCredentials: awsconfig.DefaultSharedCredentialsFilename(),
		},
		{
			name:            "both_overridden",
			env:             map[string]string{"AWS_CONFIG_FILE": "/tmp/cfg", "AWS_SHARED_CREDENTIALS_FILE": "/tmp/creds"},
			wantConfig:      "/tmp/cfg",
			wantCredentials: "/tmp/creds",
		},
		{
			name:            "config_only_overridden",
			env:             map[string]string{"AWS_CONFIG_FILE": "/tmp/cfg"},
			wantConfig:      "/tmp/cfg",
			wantCredentials: awsconfig.DefaultSharedCredentialsFilename(),
		},
		{
			name:            "blank_override_falls_back",
			env:             map[string]string{"AWS_CONFIG_FILE": "  "},
			wantConfig:      awsconfig.DefaultSharedConfigFilename(),
			wantCredentials: awsconfig.DefaultSharedCredentialsFilename(),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(key string) string { return c.env[key] }
			gotConfig, gotCredentials := SharedConfigFilePaths(getenv)
			if gotConfig != c.wantConfig || gotCredentials != c.wantCredentials {
				t.Fatalf("SharedConfigFilePaths = (%q, %q), want (%q, %q)",
					gotConfig, gotCredentials, c.wantConfig, c.wantCredentials)
			}
		})
	}
}

func TestSharedConfigKind(t *testing.T) {
	cases := []struct {
		name string
		sc   awsconfig.SharedConfig
		want string
	}{
		{"empty", awsconfig.SharedConfig{}, ""},
		{"static", awsconfig.SharedConfig{Credentials: aws.Credentials{AccessKeyID: "k", SecretAccessKey: "s"}}, "static"},
		{"process", awsconfig.SharedConfig{CredentialProcess: "/bin/creds"}, "process"},
		{"sso_session", awsconfig.SharedConfig{SSOSessionName: "corp"}, "sso"},
		{"sso_legacy", awsconfig.SharedConfig{SSOStartURL: "https://example.awsapps.com/start"}, "sso"},
		{"assume_role", awsconfig.SharedConfig{RoleARN: "arn:aws:iam::111111111111:role/X"}, "assume-role"},
		// role_arn chained off an SSO source still classifies by the role.
		{"assume_role_over_sso", awsconfig.SharedConfig{RoleARN: "arn:aws:iam::111111111111:role/X", SSOSessionName: "corp"}, "assume-role"},
		// web-identity requires a role ARN too; the token file wins.
		{"web_identity", awsconfig.SharedConfig{RoleARN: "arn:aws:iam::111111111111:role/X", WebIdentityTokenFile: "/tmp/token"}, "web-identity"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sharedConfigKind(c.sc); got != c.want {
				t.Fatalf("sharedConfigKind = %q, want %q", got, c.want)
			}
		})
	}
}

func TestConfigSectionProfile(t *testing.T) {
	cases := []struct {
		section string
		want    string
		ok      bool
	}{
		{"default", "default", true},
		{"DEFAULT", "DEFAULT", true},
		{"profile dev", "dev", true},
		{"profile  spaced", "spaced", true},
		{"sso-session corp", "", false},
		{"services local", "", false},
		{"profile ", "", false},
		{"dev", "", false}, // unprefixed non-default config section is not a profile
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := configSectionProfile(c.section)
		if got != c.want || ok != c.ok {
			t.Errorf("configSectionProfile(%q) = (%q, %v), want (%q, %v)", c.section, got, ok, c.want, c.ok)
		}
	}
}
