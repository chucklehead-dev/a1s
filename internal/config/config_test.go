package config

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestConfigRoundTrip_ViewsAndFetch verifies the views + fetch sections
// survive a save/load cycle, including column order within each resource type
// and the per-view sortColumn.
func TestConfigRoundTrip_ViewsAndFetch(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	var cfg Config
	cfg.Views = map[string]View{
		// Order matters: this exact sequence must come back unchanged.
		"AWS::EC2::Instance": {Columns: []string{"InstanceId", "State", "Arn", "InstanceType"}, SortColumn: "InstanceId:asc"},
		"AWS::S3::Bucket":    {Columns: []string{"Arn", "tag:Team"}},
	}
	cfg.Fetch = FetchSettings{
		PageSize:       30,
		PrefetchPages:  2,
		DetailFetchers: 4,
		Burst:          12,
		RatePerSecond:  7.5,
		PrefetchAhead:  150,
	}

	if err := st.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	got, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	if !reflect.DeepEqual(got.Views, cfg.Views) {
		t.Errorf("views round-trip mismatch\n got: %#v\nwant: %#v", got.Views, cfg.Views)
	}
	if got.Fetch != cfg.Fetch {
		t.Errorf("fetch round-trip mismatch\n got: %#v\nwant: %#v", got.Fetch, cfg.Fetch)
	}
}

// TestSetView verifies the view helpers: first write initializes the map,
// updates preserve sibling fields at call sites that read-modify-write, and
// storing an empty view deletes the entry instead of persisting a stub.
func TestSetView(t *testing.T) {
	var cfg Config

	cfg.SetView("AWS::S3::Bucket", View{Columns: []string{"Arn"}})
	if got := cfg.View("AWS::S3::Bucket").Columns; !reflect.DeepEqual(got, []string{"Arn"}) {
		t.Fatalf("View().Columns = %#v, want [Arn]", got)
	}

	view := cfg.View("AWS::S3::Bucket")
	view.SortColumn = "Arn:desc"
	cfg.SetView("AWS::S3::Bucket", view)
	if got := cfg.View("AWS::S3::Bucket"); got.SortColumn != "Arn:desc" || len(got.Columns) != 1 {
		t.Fatalf("read-modify-write lost a field: %#v", got)
	}

	cfg.SetView("AWS::S3::Bucket", View{})
	if _, ok := cfg.Views["AWS::S3::Bucket"]; ok {
		t.Fatal("SetView(empty) should delete the entry")
	}
	if got := cfg.View("AWS::S3::Bucket"); !got.Empty() {
		t.Fatalf("View() after delete = %#v, want zero", got)
	}
}

func TestConfigV3RoundTrip_ScopeCollectionsAndSensitiveSplit(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	cfg := Config{
		Version: CurrentConfigVersion,
		Credentials: []Credential{
			{
				ID:         "sdk-default",
				Alias:      "default",
				Provider:   CredentialProviderSDKProfile,
				SDKProfile: &SDKProfileCredentialProvider{Profile: "platform"},
			},
			{
				ID:       "sso-prod",
				Alias:    "prod-sso",
				Provider: CredentialProviderSSORegistration,
				SSORegistration: &SSORegistrationCredentialProvider{
					StartURL: "https://acme.awsapps.com/start",
					Region:   "us-east-1",
				},
			},
			{
				ID:       "prod-admin",
				Alias:    "prod-admin",
				Provider: CredentialProviderSSORole,
				SSORole: &SSORoleCredentialProvider{
					RegistrationCredentialID: "sso-prod",
					AccountID:                "123456789012",
					AccountName:              "Production",
					RoleName:                 "AdministratorAccess",
				},
			},
			{
				ID:       "audit",
				Alias:    "audit",
				Provider: CredentialProviderAssumeRole,
				AssumeRole: &AssumeRoleCredentialProvider{
					SourceCredentialID: "prod-admin",
					RoleARN:            "arn:aws:iam::123456789012:role/Audit",
					SessionName:        "a1s-audit",
					ExternalID:         "external",
					Policy:             `{"Version":"2012-10-17","Statement":[]}`,
					SourceIdentity:     "operator",
					Tags:               []CredentialTag{{Key: "project", Value: "a1s"}},
					TransitiveTagKeys:  []string{"project"},
					DurationSeconds:    1800,
				},
			},
		},
		RegionScopes: []RegionScope{
			{ID: "prod-use1", Alias: "prod", CredentialID: "prod-admin", Region: "us-east-1"},
			{ID: "audit-usw2", Alias: "audit", CredentialID: "audit", Region: "us-west-2"},
		},
		GroupScopes: []GroupScope{{
			ID:             "all-prod",
			Alias:          "prod-all",
			RegionScopeIDs: []RegionScopeID{"prod-use1", "audit-usw2"},
		}},
		ScopeAliasReservations: []ScopeAliasReservation{
			{Alias: "prod", OwnerKind: AliasOwnerRegionScope, OwnerID: "prod-use1"},
			{Alias: "audit", OwnerKind: AliasOwnerRegionScope, OwnerID: "audit-usw2"},
			{Alias: "prod-all", OwnerKind: AliasOwnerGroupScope, OwnerID: "all-prod"},
		},
		ActiveScope: ActiveScope{
			Kind:         ScopeKindGroup,
			ID:           "all-prod",
			ResourceType: "AWS::S3::Bucket",
		},
		ResourceTypeAliases: map[string]string{"buckets": "AWS::S3::Bucket"},
		BulkWarnings: BulkWarningSettings{
			DismissedDefault:    true,
			InitialThreshold:    500,
			ThresholdMultiplier: 5,
		},
		Delete: DeleteSettings{
			ParallelChunkSize:          3,
			IgnoreFurtherErrorsDefault: true,
		},
	}

	if err := st.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	got, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if got.Version != CurrentConfigVersion {
		t.Errorf("version = %d, want %d", got.Version, CurrentConfigVersion)
	}
	if !reflect.DeepEqual(got.Credentials, cfg.Credentials) {
		t.Errorf("credentials mismatch\n got: %#v\nwant: %#v", got.Credentials, cfg.Credentials)
	}
	if !reflect.DeepEqual(got.RegionScopes, cfg.RegionScopes) {
		t.Errorf("regionScopes mismatch\n got: %#v\nwant: %#v", got.RegionScopes, cfg.RegionScopes)
	}
	if !reflect.DeepEqual(got.GroupScopes, cfg.GroupScopes) {
		t.Errorf("groupScopes mismatch\n got: %#v\nwant: %#v", got.GroupScopes, cfg.GroupScopes)
	}
	if !reflect.DeepEqual(got.ScopeAliasReservations, cfg.ScopeAliasReservations) {
		t.Errorf("scopeAliasReservations mismatch\n got: %#v\nwant: %#v", got.ScopeAliasReservations, cfg.ScopeAliasReservations)
	}
	if got.ActiveScope != cfg.ActiveScope {
		t.Errorf("activeScope = %#v, want %#v", got.ActiveScope, cfg.ActiveScope)
	}

	configData, err := os.ReadFile(st.configPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"credentials:", "regionScopes:", "groupScopes:", "scopeAliasReservations:", "activeScope:", "resourceTypeAliases:"} {
		if !strings.Contains(string(configData), want) {
			t.Errorf("config missing %q:\n%s", want, configData)
		}
	}
	for _, secret := range []string{"clientSecret", "accessToken", "refreshToken"} {
		if strings.Contains(string(configData), secret) {
			t.Errorf("config.yaml contains sensitive key %q:\n%s", secret, configData)
		}
	}

	expires := time.Now().Add(time.Hour).Round(time.Second)
	creds := Creds{SSORegistrations: map[CredentialID]SSOCreds{
		"sso-prod": {
			ClientID:            "client-123",
			ClientSecret:        "secret-xyz",
			RegistrationExpires: expires,
			AccessToken:         "access-abc",
			RefreshToken:        "refresh-def",
			TokenExpires:        expires,
		},
	}}
	if err := st.Creds.SetPassphrase("test-passphrase"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	if err := st.Creds.Save(creds); err != nil {
		t.Fatalf("Save creds: %v", err)
	}
	gotCreds, err := st.Creds.Load()
	if err != nil {
		t.Fatalf("Load creds: %v", err)
	}
	assertSSOCredsEqual(t, gotCreds.SSORegistrations["sso-prod"], creds.SSORegistrations["sso-prod"])
}

func assertSSOCredsEqual(t *testing.T, got, want SSOCreds) {
	t.Helper()
	if got.ClientID != want.ClientID ||
		got.ClientSecret != want.ClientSecret ||
		got.AccessToken != want.AccessToken ||
		got.RefreshToken != want.RefreshToken {
		t.Errorf("sso credential strings mismatch\n got: %#v\nwant: %#v", got, want)
	}
	if !got.RegistrationExpires.Equal(want.RegistrationExpires) {
		t.Errorf("RegistrationExpires: got %v, want %v", got.RegistrationExpires, want.RegistrationExpires)
	}
	if !got.TokenExpires.Equal(want.TokenExpires) {
		t.Errorf("TokenExpires: got %v, want %v", got.TokenExpires, want.TokenExpires)
	}
}

func TestDefaultConfigMaterializesEffectiveDefaults(t *testing.T) {
	got := DefaultConfig()
	if got.Version != CurrentConfigVersion {
		t.Fatalf("Version = %d, want %d", got.Version, CurrentConfigVersion)
	}
	if got.FetchConfig() != (Config{}).FetchConfig() {
		t.Fatalf("FetchConfig() = %#v, want zero-config effective defaults %#v", got.FetchConfig(), (Config{}).FetchConfig())
	}
	if got.DeleteConfig() != (Config{}).DeleteConfig() {
		t.Fatalf("DeleteConfig() = %#v, want zero-config effective defaults %#v", got.DeleteConfig(), (Config{}).DeleteConfig())
	}
	if got.BulkWarningConfig() != (Config{}).BulkWarningConfig() {
		t.Fatalf("BulkWarningConfig() = %#v, want zero-config effective defaults %#v", got.BulkWarningConfig(), (Config{}).BulkWarningConfig())
	}
	if len(got.Credentials) != 0 || len(got.RegionScopes) != 0 || len(got.GroupScopes) != 0 {
		t.Fatalf("DefaultConfig should not create credentials or scopes: %#v", got)
	}
	for alias, wantType := range map[string]string{
		"buckets":         "AWS::S3::Bucket",
		"ec2":             "AWS::EC2::Instance",
		"volumes":         "AWS::EC2::Volume",
		"rds":             "AWS::RDS::DBInstance",
		"ecs-services":    "AWS::ECS::Service",
		"kms-aliases":     "AWS::KMS::Alias",
		"db-snapshots":    "AWS::RDS::DBSnapshot",
		"security-groups": "AWS::EC2::SecurityGroup",
	} {
		if gotType := got.ResourceTypeAliases[alias]; gotType != wantType {
			t.Fatalf("ResourceTypeAliases[%q] = %q, want %q", alias, gotType, wantType)
		}
	}

	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := st.SaveConfig(got); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	loaded, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !reflect.DeepEqual(loaded, got) {
		t.Fatalf("round-trip default config\n got: %#v\nwant: %#v", loaded, got)
	}
}

func TestDefaultResourceTypeAliasesReturnsEditableCopy(t *testing.T) {
	first := DefaultResourceTypeAliases()
	first["buckets"] = "AWS::S3::AccessPoint"
	first["local-only"] = "AWS::S3::Bucket"

	second := DefaultResourceTypeAliases()
	if got := second["buckets"]; got != "AWS::S3::Bucket" {
		t.Fatalf("DefaultResourceTypeAliases reused caller-mutated map: buckets=%q", got)
	}
	if _, ok := second["local-only"]; ok {
		t.Fatal("DefaultResourceTypeAliases retained caller-added alias")
	}

	cfg := DefaultConfig()
	cfg.ResourceTypeAliases["buckets"] = "AWS::S3::AccessPoint"
	next := DefaultConfig()
	if got := next.ResourceTypeAliases["buckets"]; got != "AWS::S3::Bucket" {
		t.Fatalf("DefaultConfig reused caller-mutated alias map: buckets=%q", got)
	}
}

func TestLoadConfigMissingReturnsDefaults(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	got, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !reflect.DeepEqual(got, DefaultConfig()) {
		t.Fatalf("missing config\n got: %#v\nwant: %#v", got, DefaultConfig())
	}
}

func TestSeedDefaultsIfMissing(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	// First launch: no file yet → a seed is written.
	if exists, err := st.ConfigExists(); err != nil || exists {
		t.Fatalf("ConfigExists before seed = (%v, %v), want (false, nil)", exists, err)
	}
	seeded, err := st.SeedDefaultsIfMissing()
	if err != nil {
		t.Fatalf("SeedDefaultsIfMissing: %v", err)
	}
	if !seeded {
		t.Fatal("first SeedDefaultsIfMissing should write a seed")
	}
	got, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(got.Metrics.Views) == 0 {
		t.Fatal("seeded config carries no metrics views")
	}

	// A user edit then a second seed call must NOT overwrite (seed-only-on-create).
	got.Metrics.Views = map[string][]MetricView{
		"AWS::Custom::Thing": {{Name: "default", Namespace: "X", Charts: []MetricChart{{Metric: "M", Stat: "Sum"}}}},
	}
	if err := st.SaveConfig(got); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	seeded, err = st.SeedDefaultsIfMissing()
	if err != nil {
		t.Fatalf("second SeedDefaultsIfMissing: %v", err)
	}
	if seeded {
		t.Fatal("SeedDefaultsIfMissing overwrote an existing config")
	}
	after, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig after: %v", err)
	}
	if _, ok := after.Metrics.Views["AWS::Custom::Thing"]; !ok {
		t.Fatal("user edit was lost: seeding is not create-only")
	}
}

func TestLoadConfigRejectsUnsupportedSchemaVersion(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := os.WriteFile(st.configPath(), []byte("version: 2\ncredentialContexts: []\n"), 0o644); err != nil {
		t.Fatalf("write v2 config: %v", err)
	}
	_, err = st.LoadConfig()
	if err == nil {
		t.Fatal("LoadConfig succeeded for v2 config")
	}
	for _, want := range []string{"unsupported config schema version 2", "requires version 3", "a1s --reset-config", "v3 scope schema"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("LoadConfig error %q missing %q", err, want)
		}
	}
}

// TestConfig_PreservesKeyCase guards the bug where viper lowercased keys: the
// mixed-case resource-type map keys and the camelCase v3 scope fields must
// survive a round-trip unchanged, and a second save must not introduce a
// lowercased duplicate of a column key.
func TestConfig_PreservesKeyCase(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	cfg := Config{
		Credentials: []Credential{
			{
				ID:       "sso-prod",
				Alias:    "prod-sso",
				Provider: CredentialProviderSSORegistration,
				SSORegistration: &SSORegistrationCredentialProvider{
					StartURL: "https://acme.awsapps.com/start",
					Region:   "us-east-1",
				},
			},
			{
				ID:       "prod-admin",
				Alias:    "prod-admin",
				Provider: CredentialProviderSSORole,
				SSORole: &SSORoleCredentialProvider{
					RegistrationCredentialID: "sso-prod",
					AccountID:                "123456789012",
					AccountName:              "Example Org - Management Account",
					RoleName:                 "AdministratorAccess",
				},
			},
		},
		RegionScopes: []RegionScope{{
			ID:           "prod-use1",
			Alias:        "prod",
			CredentialID: "prod-admin",
			Region:       "us-east-1",
		}},
		ActiveScope: ActiveScope{
			Kind:         ScopeKindRegion,
			ID:           "prod-use1",
			ResourceType: "AWS::S3::Bucket",
		},
	}
	cfg.Views = map[string]View{
		"AWS::S3::Bucket": {Columns: []string{"Arn", "DomainName", "Tags"}},
	}

	// Two saves: the duplicate-key bug only surfaced on the second write.
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig 1: %v", err)
	}
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig 2: %v", err)
	}

	got, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	if got.ActiveScope.ResourceType != "AWS::S3::Bucket" {
		t.Errorf("activeScope.resourceType = %q, want AWS::S3::Bucket", got.ActiveScope.ResourceType)
	}
	if got.Credentials[1].SSORole == nil || got.Credentials[1].SSORole.AccountID != "123456789012" {
		t.Errorf("credentials[1].ssoRole.accountId lost case or value: %#v", got.Credentials)
	}

	// Exactly one view key, with original case (no lowercased duplicate).
	if len(got.Views) != 1 {
		t.Errorf("views has %d keys, want 1 (lowercased duplicate?): %#v", len(got.Views), got.Views)
	}
	if !reflect.DeepEqual(got.Views["AWS::S3::Bucket"].Columns, []string{"Arn", "DomainName", "Tags"}) {
		t.Errorf("views[AWS::S3::Bucket].Columns = %#v, want [Arn DomainName Tags] (case lost?)", got.Views["AWS::S3::Bucket"].Columns)
	}

	// The serialized file must contain the mixed-case key verbatim.
	data, err := os.ReadFile(st.configPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "AWS::S3::Bucket:") {
		t.Errorf("config file missing mixed-case key; got:\n%s", data)
	}
	if strings.Contains(string(data), "aws::s3::bucket") {
		t.Errorf("config file contains lowercased duplicate key; got:\n%s", data)
	}
}

// TestConfigRoundTrip_MetricsSection locks the metrics: section round-trip:
// per-type named views, a custom view, per-chart fields, and CloudFormation
// type-name key case all survive a save/load cycle.
func TestConfigRoundTrip_MetricsSection(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := Config{
		Version: CurrentConfigVersion,
		Metrics: MetricsSettings{
			Views: map[string][]MetricView{
				"AWS::Lambda::Function": {{
					Name:      "default",
					Namespace: "AWS/Lambda",
					Range:     "3h",
					Charts: []MetricChart{
						{Label: "Invocations", Metric: "Invocations", Stat: "Sum", Dimensions: map[string]string{"FunctionName": "{identifier}"}},
						{Label: "Burn", Namespace: "MyCo/Lambda", Metric: "ErrorBudgetBurn", Stat: "Average", Period: 300, Dimensions: map[string]string{"FunctionName": "{identifier}"}},
					},
				}},
			},
			Custom: map[string]MetricView{
				"payments-health": {
					Range: "24h",
					Charts: []MetricChart{
						{Label: "API 5XX", Namespace: "AWS/ApiGateway", Metric: "5XXError", Stat: "Sum", Dimensions: map[string]string{"ApiName": "payments-api"}},
					},
				},
			},
		},
	}
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	got, err := st.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !reflect.DeepEqual(got.Metrics, cfg.Metrics) {
		t.Fatalf("metrics section round-trip\n got: %#v\nwant: %#v", got.Metrics, cfg.Metrics)
	}
	data, err := os.ReadFile(st.configPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "AWS::Lambda::Function:") {
		t.Errorf("config file missing mixed-case metrics type key; got:\n%s", data)
	}
}

// TestCreds_NoSingletonKeys locks the v3 credentials shape: sensitive material
// is keyed by SSO registration credential ID and must not reintroduce singleton
// sso/role sections.
func TestCreds_NoSingletonKeys(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	creds := Creds{SSORegistrations: map[CredentialID]SSOCreds{
		"sso-prod": {ClientID: "client-123", AccessToken: "token-abc"},
	}}
	if err := st.Creds.SetPassphrase("test-passphrase"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	if err := st.Creds.Save(creds); err != nil {
		t.Fatalf("Save: %v", err)
	}

	fcs, ok := st.Creds.(*fileCredStore)
	if !ok {
		t.Fatalf("Creds is %T, want *fileCredStore", st.Creds)
	}
	data, err := os.ReadFile(fcs.path())
	if err != nil {
		t.Fatal(err)
	}
	for _, stale := range []string{"\nsso:", "\nrole:"} {
		if strings.Contains(string(data), stale) {
			t.Errorf("credentials file contains stale singleton section %q; got:\n%s", stale, data)
		}
	}
	if strings.Contains(string(data), "client-123") || strings.Contains(string(data), "token-abc") {
		t.Errorf("credentials file exposed plaintext material:\n%s", data)
	}

	got, err := st.Creds.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.SSORegistrations["sso-prod"].ClientID != "client-123" || got.SSORegistrations["sso-prod"].AccessToken != "token-abc" {
		t.Errorf("creds round-trip mismatch: got %#v", got.SSORegistrations)
	}
}

// TestCreds_AtomicWrite0600 verifies the credentials file is written with 0600
// perms (never a transient world-readable 0644 inode), exposes only the encrypted
// envelope on disk, and round-trips every decrypted field.
func TestCreds_AtomicWrite0600(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	expires := time.Now().Add(time.Hour).Round(time.Second)
	creds := Creds{SSORegistrations: map[CredentialID]SSOCreds{
		"sso-prod": {
			ClientID:            "client-123",
			ClientSecret:        "secret-xyz",
			AccessToken:         "access-abc",
			RefreshToken:        "refresh-def",
			RegistrationExpires: time.Now().Add(24 * time.Hour).Round(time.Second),
			TokenExpires:        expires,
		},
	}}

	if err := st.Creds.SetPassphrase("test-passphrase"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	if err := st.Creds.Save(creds); err != nil {
		t.Fatalf("Save: %v", err)
	}

	fcs := st.Creds.(*fileCredStore)
	info, err := os.Stat(fcs.path())
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("credentials file mode = %o, want 600", perm)
	}

	data, err := os.ReadFile(fcs.path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "age:") {
		t.Errorf("credentials file missing encrypted age payload:\n%s", data)
	}
	for _, secret := range []string{"clientId", "clientSecret", "accessToken", "refreshToken", "secret-xyz", "access-abc", "refresh-def"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("credentials file exposed plaintext %q:\n%s", secret, data)
		}
	}

	got, err := st.Creds.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	gotSSO := got.SSORegistrations["sso-prod"]
	wantSSO := creds.SSORegistrations["sso-prod"]
	if gotSSO.ClientID != wantSSO.ClientID ||
		gotSSO.ClientSecret != wantSSO.ClientSecret ||
		gotSSO.AccessToken != wantSSO.AccessToken ||
		gotSSO.RefreshToken != wantSSO.RefreshToken {
		t.Errorf("string fields mismatch after round-trip: got %#v", gotSSO)
	}
	// Compare instants with Equal (yaml round-trips via RFC3339, dropping the
	// monotonic clock reading and normalizing location).
	if !gotSSO.RegistrationExpires.Equal(wantSSO.RegistrationExpires) {
		t.Errorf("RegistrationExpires: got %v, want %v", gotSSO.RegistrationExpires, wantSSO.RegistrationExpires)
	}
	if !gotSSO.TokenExpires.Equal(wantSSO.TokenExpires) {
		t.Errorf("TokenExpires: got %v, want %v", gotSSO.TokenExpires, wantSSO.TokenExpires)
	}
}

func TestCreds_EncryptedRequiresPassphrase(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	creds := Creds{SSORegistrations: map[CredentialID]SSOCreds{
		"sso-prod": {ClientID: "client-123", ClientSecret: "secret-xyz"},
	}}
	if err := st.Creds.SetPassphrase("correct horse battery staple"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	if err := st.Creds.Save(creds); err != nil {
		t.Fatalf("Save: %v", err)
	}

	locked, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore locked: %v", err)
	}
	encrypted, err := locked.Creds.Encrypted()
	if err != nil {
		t.Fatalf("Encrypted: %v", err)
	}
	if !encrypted {
		t.Fatal("credentials should report encrypted")
	}
	if _, err := locked.Creds.Load(); !errors.Is(err, ErrCredentialsLocked) {
		t.Fatalf("Load locked error = %v, want ErrCredentialsLocked", err)
	}
	if err := locked.Creds.Unlock("wrong"); err == nil {
		t.Fatal("Unlock with wrong passphrase should fail")
	}
	if err := locked.Creds.Unlock("correct horse battery staple"); err != nil {
		t.Fatalf("Unlock correct passphrase: %v", err)
	}
	got, err := locked.Creds.Load()
	if err != nil {
		t.Fatalf("Load unlocked: %v", err)
	}
	if got.SSORegistrations["sso-prod"].ClientSecret != "secret-xyz" {
		t.Fatalf("decrypted creds = %#v", got.SSORegistrations)
	}
}

func TestCreds_SaveSensitiveRequiresPassphrase(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	creds := Creds{SSORegistrations: map[CredentialID]SSOCreds{
		"sso-prod": {ClientID: "client-123"},
	}}
	if err := st.Creds.Save(creds); !errors.Is(err, ErrCredentialsNeedPassphrase) {
		t.Fatalf("Save without passphrase error = %v, want ErrCredentialsNeedPassphrase", err)
	}
}

func TestCreds_ZeroSaveDoesNotRequirePassphrase(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := st.Creds.Save(Creds{}); err != nil {
		t.Fatalf("Save zero creds: %v", err)
	}
	encrypted, err := st.Creds.Encrypted()
	if err != nil {
		t.Fatalf("Encrypted: %v", err)
	}
	if encrypted {
		t.Fatal("zero credentials should not be encrypted")
	}
	got, err := st.Creds.Load()
	if err != nil {
		t.Fatalf("Load zero creds: %v", err)
	}
	if !got.IsZero() {
		t.Fatalf("zero creds load = %#v", got)
	}
}

func TestCreds_NonEmptyPlaintextUnsupported(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fcs := st.Creds.(*fileCredStore)
	if err := os.WriteFile(fcs.path(), []byte("ssoRegistrations:\n  stale:\n    clientId: stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Creds.Load(); !errors.Is(err, ErrUnsupportedPlaintextCredential) {
		t.Fatalf("Load plaintext error = %v, want ErrUnsupportedPlaintextCredential", err)
	}
}

// TestTokenValid_Skew verifies the TokenSkew margin: a token expiring within the
// skew window is treated as already-expired so it gets refreshed early.
func TestTokenValid_Skew(t *testing.T) {
	mk := func(d time.Duration) SSOCreds {
		return SSOCreds{
			AccessToken:  "a",
			RefreshToken: "r",
			TokenExpires: time.Now().Add(d),
		}
	}
	if !mk(2 * time.Hour).TokenValid() {
		t.Error("token expiring in 2h should be valid")
	}
	if mk(TokenSkew / 2).TokenValid() {
		t.Error("token expiring within the skew window should be treated as invalid")
	}
	if mk(-time.Hour).TokenValid() {
		t.Error("expired token should be invalid")
	}
}

func TestScopeKeyedSSOCredValidity(t *testing.T) {
	now := time.Now()
	creds := Creds{SSORegistrations: map[CredentialID]SSOCreds{
		"valid": {
			ClientID:            "client",
			ClientSecret:        "secret",
			RegistrationExpires: now.Add(time.Hour),
			AccessToken:         "access",
			RefreshToken:        "refresh",
			TokenExpires:        now.Add(time.Hour),
		},
		"expired": {
			ClientID:            "client",
			ClientSecret:        "secret",
			RegistrationExpires: now.Add(-time.Hour),
			AccessToken:         "access",
			RefreshToken:        "refresh",
			TokenExpires:        now.Add(-time.Hour),
		},
	}}
	if !creds.TokenValidFor("valid") {
		t.Error("valid context token should be valid")
	}
	if !creds.ClientRegistrationValidFor("valid") {
		t.Error("valid context registration should be valid")
	}
	if creds.TokenValidFor("expired") {
		t.Error("expired context token should be invalid")
	}
	if creds.ClientRegistrationValidFor("expired") {
		t.Error("expired context registration should be invalid")
	}
	if creds.TokenValidFor("missing") {
		t.Error("missing context token should be invalid")
	}
	if creds.ClientRegistrationValidFor("missing") {
		t.Error("missing context registration should be invalid")
	}
}

// TestFetchConfig_DefaultsFillZeroFields verifies that unset persisted fields
// fall back to defaultFetchConfig while set fields are preserved. Note:
// PrefetchPages is special — 0 is a meaningful value ("don't prefetch"), so only
// a negative value is treated as unset.
func TestFetchConfig_DefaultsFillZeroFields(t *testing.T) {
	d := defaultFetchConfig()

	t.Run("all zero -> defaults except PrefetchPages stays 0", func(t *testing.T) {
		var cfg Config
		got := cfg.FetchConfig()
		want := d
		want.PrefetchPages = 0 // zero means "no prefetch", a valid value
		if got != want {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("partial override", func(t *testing.T) {
		var cfg Config
		cfg.Fetch.PageSize = 50
		cfg.Fetch.RatePerSecond = 2
		got := cfg.FetchConfig()
		if got.PageSize != 50 {
			t.Errorf("PageSize: got %d, want 50", got.PageSize)
		}
		if got.RatePerSecond != 2 {
			t.Errorf("RatePerSecond: got %v, want 2", got.RatePerSecond)
		}
		// untouched fields fall back to defaults (except PrefetchPages: 0 is valid)
		if got.DetailFetchers != d.DetailFetchers {
			t.Errorf("DetailFetchers: got %d, want default %d", got.DetailFetchers, d.DetailFetchers)
		}
		if got.Burst != d.Burst {
			t.Errorf("Burst: got %d, want default %d", got.Burst, d.Burst)
		}
	})

	t.Run("negative PrefetchPages -> default", func(t *testing.T) {
		var cfg Config
		cfg.Fetch.PrefetchPages = -1
		if got := cfg.FetchConfig().PrefetchPages; got != d.PrefetchPages {
			t.Errorf("PrefetchPages: got %d, want default %d", got, d.PrefetchPages)
		}
	})

	t.Run("zero/negative PrefetchAhead -> default", func(t *testing.T) {
		for _, v := range []int{0, -5} {
			var cfg Config
			cfg.Fetch.PrefetchAhead = v
			if got := cfg.FetchConfig().PrefetchAhead; got != d.PrefetchAhead {
				t.Errorf("PrefetchAhead(%d): got %d, want default %d", v, got, d.PrefetchAhead)
			}
		}
	})

	t.Run("set PrefetchAhead preserved", func(t *testing.T) {
		var cfg Config
		cfg.Fetch.PrefetchAhead = 250
		if got := cfg.FetchConfig().PrefetchAhead; got != 250 {
			t.Errorf("PrefetchAhead: got %d, want 250", got)
		}
	})
}

func TestConfigV3BatchDefaults(t *testing.T) {
	var zero Config
	if got := zero.DeleteConfig(); got != (DeleteConfig{ParallelChunkSize: DefaultDeleteParallelChunkSize}) {
		t.Errorf("zero DeleteConfig = %#v", got)
	}
	if got := zero.BulkWarningConfig(); got != (BulkWarningConfig{
		InitialThreshold:    DefaultBulkWarningInitialThreshold,
		ThresholdMultiplier: DefaultBulkWarningThresholdMultiplier,
	}) {
		t.Errorf("zero BulkWarningConfig = %#v", got)
	}

	cfg := Config{
		Delete: DeleteSettings{
			ParallelChunkSize:          9,
			IgnoreFurtherErrorsDefault: true,
		},
		BulkWarnings: BulkWarningSettings{
			DismissedDefault:    true,
			InitialThreshold:    200,
			ThresholdMultiplier: 3,
		},
	}
	if got := cfg.DeleteConfig(); got != (DeleteConfig{ParallelChunkSize: 9, IgnoreFurtherErrorsDefault: true}) {
		t.Errorf("override DeleteConfig = %#v", got)
	}
	if got := cfg.BulkWarningConfig(); got != (BulkWarningConfig{DismissedDefault: true, InitialThreshold: 200, ThresholdMultiplier: 3}) {
		t.Errorf("override BulkWarningConfig = %#v", got)
	}

	cfg.Delete.ParallelChunkSize = -1
	cfg.BulkWarnings.InitialThreshold = 0
	cfg.BulkWarnings.ThresholdMultiplier = 1
	if got := cfg.DeleteConfig().ParallelChunkSize; got != DefaultDeleteParallelChunkSize {
		t.Errorf("invalid delete chunk default = %d, want %d", got, DefaultDeleteParallelChunkSize)
	}
	if got := cfg.BulkWarningConfig(); got.InitialThreshold != DefaultBulkWarningInitialThreshold || got.ThresholdMultiplier != DefaultBulkWarningThresholdMultiplier {
		t.Errorf("invalid bulk warning defaults = %#v", got)
	}
}

func TestConfigV3Validate(t *testing.T) {
	valid := Config{
		Credentials: []Credential{
			{ID: "sso", Provider: CredentialProviderSSORegistration, SSORegistration: &SSORegistrationCredentialProvider{StartURL: "https://acme.awsapps.com/start", Region: "us-east-1"}},
			{ID: "base", Provider: CredentialProviderSSORole, SSORole: &SSORoleCredentialProvider{RegistrationCredentialID: "sso", AccountID: "123456789012", RoleName: "Admin"}},
			{ID: "assume", Provider: CredentialProviderAssumeRole, AssumeRole: &AssumeRoleCredentialProvider{SourceCredentialID: "base", RoleARN: "arn:aws:iam::123456789012:role/Audit"}},
		},
		RegionScopes: []RegionScope{{ID: "prod", Alias: "prod", CredentialID: "assume", Region: "us-east-1"}},
		GroupScopes:  []GroupScope{{ID: "all", Alias: "all-prod", RegionScopeIDs: []RegionScopeID{"prod"}}},
		ScopeAliasReservations: []ScopeAliasReservation{
			{Alias: "prod", OwnerKind: AliasOwnerRegionScope, OwnerID: "prod"},
			{Alias: "all-prod", OwnerKind: AliasOwnerGroupScope, OwnerID: "all"},
		},
		ActiveScope: ActiveScope{Kind: ScopeKindGroup, ID: "all", ResourceType: "AWS::S3::Bucket"},
		ResourceTypeAliases: map[string]string{
			"bucket": "AWS::S3::Bucket",
		},
	}
	builtinAliases := []string{"creds", "credentials", "scope", "scopes", "aliases", "alias", "q!"}
	if issues := valid.ValidateV3(builtinAliases); len(issues) != 0 {
		t.Fatalf("valid config produced issues: %v", issues)
	}

	invalid := valid
	invalid.RegionScopes = append(invalid.RegionScopes, RegionScope{
		ID:           "staging",
		Alias:        "all-prod",
		CredentialID: "missing",
		Region:       "",
	})
	invalid.GroupScopes = append(invalid.GroupScopes, GroupScope{
		ID:             "broken",
		Alias:          "prod",
		RegionScopeIDs: []RegionScopeID{"missing", "prod", "prod"},
	})
	invalid.ResourceTypeAliases = map[string]string{
		"scope": "",
	}
	invalid.Credentials = append(invalid.Credentials, Credential{
		ID:       "bad-tags",
		Provider: CredentialProviderAssumeRole,
		AssumeRole: &AssumeRoleCredentialProvider{
			SourceCredentialID: "base",
			RoleARN:            "arn:aws:iam::123456789012:role/BadTags",
			Tags:               []CredentialTag{{Value: "missing-key"}},
			TransitiveTagKeys:  []string{""},
		},
	})
	invalid.ActiveScope = ActiveScope{Kind: ScopeKindRegion, ID: "missing", ResourceType: "AWS::EC2::Instance"}

	issues := invalid.ValidateV3(builtinAliases)
	for _, want := range []string{
		`regionScopes[1]: credentialId "missing" does not exist`,
		"regionScopes[1]: region is required",
		`regionScopes[1]: alias "all-prod" already belongs to groupScopes["all"]`,
		`groupScopes[1]: alias "prod" already belongs to regionScopes["prod"]`,
		`groupScopes[1].regionScopeIds[0]: regionScope "missing" does not exist`,
		`groupScopes[1].regionScopeIds[2]: duplicate member "prod" first used at regionScopeIds[1]`,
		`resourceTypeAliases["scope"]: conflicts with built-in command alias`,
		`resourceTypeAliases["scope"]: resource type is required`,
		`credentials[3]: assumeRole.tags[0].key is required`,
		`credentials[3]: assumeRole.transitiveTagKeys[0] is required`,
		`activeScope: region scope "missing" does not exist`,
	} {
		if !containsString(issues, want) {
			t.Errorf("missing issue %q in %v", want, issues)
		}
	}
}

func TestScopeIndexResolvesTargetsAndAliases(t *testing.T) {
	cfg := Config{
		Credentials: []Credential{{ID: "creds", Provider: CredentialProviderSDKProfile}},
		RegionScopes: []RegionScope{
			{ID: "prod-use1", Alias: "prod", CredentialID: "creds", Region: "us-east-1"},
			{ID: "prod-usw2", Alias: "prod-west", CredentialID: "creds", Region: "us-west-2"},
		},
		GroupScopes: []GroupScope{{
			ID:             "prod-all",
			Alias:          "all-prod",
			RegionScopeIDs: []RegionScopeID{"prod-use1", "prod-usw2"},
		}},
		ScopeAliasReservations: []ScopeAliasReservation{
			{Alias: "all-prod", OwnerKind: AliasOwnerGroupScope, OwnerID: "prod-all"},
			{Alias: "prod", OwnerKind: AliasOwnerRegionScope, OwnerID: "prod-use1"},
			{Alias: "prod-west", OwnerKind: AliasOwnerRegionScope, OwnerID: "prod-usw2"},
		},
		ActiveScope:         ActiveScope{Kind: ScopeKindGroup, ID: "prod-all", ResourceType: "AWS::S3::Bucket"},
		ResourceTypeAliases: map[string]string{"buckets": "AWS::S3::Bucket"},
	}
	idx, issues := cfg.ScopeIndex([]string{"creds", "credentials", "scope", "scopes", "aliases", "alias", "q!"})
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	if ref, ok := idx.ScopeByAlias("all-prod"); !ok || ref != (ScopeRef{Kind: ScopeKindGroup, ID: "prod-all"}) {
		t.Fatalf("ScopeByAlias(all-prod) = %#v,%v", ref, ok)
	}
	if ref, typeName, ok := idx.ResolveActiveScope(cfg.ActiveScope); !ok || ref.Kind != ScopeKindGroup || ref.ID != "prod-all" || typeName != "AWS::S3::Bucket" {
		t.Fatalf("ResolveActiveScope = %#v,%q,%v", ref, typeName, ok)
	}
	if typeName, ok := idx.ResourceTypeByAlias("buckets"); !ok || typeName != "AWS::S3::Bucket" {
		t.Fatalf("ResourceTypeByAlias = %q,%v", typeName, ok)
	}
	members, ok := idx.RegionScopesForScope(ScopeRef{Kind: ScopeKindGroup, ID: "prod-all"})
	if !ok {
		t.Fatal("RegionScopesForScope(group) failed")
	}
	if got, want := []RegionScopeID{members[0].ID, members[1].ID}, []RegionScopeID{"prod-use1", "prod-usw2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("group member order = %v, want %v", got, want)
	}
	members[0].Alias = "mutated"
	again, _ := idx.RegionScopesForScope(ScopeRef{Kind: ScopeKindGroup, ID: "prod-all"})
	if again[0].Alias != "prod" {
		t.Fatalf("RegionScopesForScope returned mutable backing state: %#v", again[0])
	}
}

func TestScopeIndexValidateCredentialChains(t *testing.T) {
	cfg := Config{
		Credentials: []Credential{
			{ID: "base", Provider: CredentialProviderSDKProfile},
			{ID: "first", Provider: CredentialProviderAssumeRole, AssumeRole: &AssumeRoleCredentialProvider{SourceCredentialID: "base", RoleARN: "arn:aws:iam::123456789012:role/First", DurationSeconds: 7200}},
			{ID: "nested", Provider: CredentialProviderAssumeRole, AssumeRole: &AssumeRoleCredentialProvider{SourceCredentialID: "first", RoleARN: "arn:aws:iam::123456789012:role/Nested", DurationSeconds: 7200}},
			{ID: "cycle-a", Provider: CredentialProviderAssumeRole, AssumeRole: &AssumeRoleCredentialProvider{SourceCredentialID: "cycle-b", RoleARN: "arn:aws:iam::123456789012:role/A"}},
			{ID: "cycle-b", Provider: CredentialProviderAssumeRole, AssumeRole: &AssumeRoleCredentialProvider{SourceCredentialID: "cycle-a", RoleARN: "arn:aws:iam::123456789012:role/B"}},
		},
	}
	issues := cfg.ValidateV3(nil)
	for _, want := range []string{
		`credentials[2]: assumeRole.durationSeconds cannot exceed 3600 when sourceCredentialId "first" is also assumeRole`,
		`credentials[3]: assumeRole source chain contains cycle at "cycle-a"`,
		`credentials[4]: assumeRole source chain contains cycle at "cycle-b"`,
	} {
		if !containsString(issues, want) {
			t.Errorf("missing issue %q in %v", want, issues)
		}
	}
	if containsString(issues, `credentials[1]: assumeRole.durationSeconds cannot exceed 3600 when sourceCredentialId "base" is also assumeRole`) {
		t.Errorf("first assume role from SDK source should not be capped as chained: %v", issues)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// TestConfigCloneIsDeep pins Clone's independence: mutating the clone's nested
// pointer and map fields must not leak into the original (the property the
// optimistic-mutation rollback in cmd/a1s depends on).
func TestConfigCloneIsDeep(t *testing.T) {
	orig := Config{
		Credentials: []Credential{{
			ID:         "sdk",
			Alias:      "sdk",
			Provider:   CredentialProviderSDKProfile,
			SDKProfile: &SDKProfileCredentialProvider{Profile: "prod"},
		}},
		RegionScopes:        []RegionScope{{ID: "east", Alias: "east", CredentialID: "sdk", Region: "us-east-1"}},
		ResourceTypeAliases: map[string]string{"b": "AWS::S3::Bucket"},
	}

	clone, err := orig.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	clone.Credentials[0].Alias = "mutated"
	clone.Credentials[0].SDKProfile.Profile = "mutated"
	clone.RegionScopes[0].Region = "mutated"
	clone.ResourceTypeAliases["b"] = "mutated"

	if orig.Credentials[0].Alias != "sdk" || orig.Credentials[0].SDKProfile.Profile != "prod" {
		t.Fatalf("clone mutation leaked into original credential: %+v", orig.Credentials[0])
	}
	if orig.RegionScopes[0].Region != "us-east-1" {
		t.Fatalf("clone mutation leaked into original region scope: %+v", orig.RegionScopes[0])
	}
	if orig.ResourceTypeAliases["b"] != "AWS::S3::Bucket" {
		t.Fatalf("clone mutation leaked into original alias map: %v", orig.ResourceTypeAliases)
	}
}
