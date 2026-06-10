// Package config holds the non-sensitive application configuration and the
// sensitive credential store, split into two files by sensitivity. This split
// is a deliberate security boundary: swapping CredStore for a keychain or
// encrypted-file backend should touch nothing outside this package.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"
	"filippo.io/age/armor"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"gopkg.in/yaml.v3"
)

// Config holds non-sensitive configuration persisted to config.yaml.
//
// Persistence uses yaml.v3 directly (not viper) because viper lowercases every
// key it manages. That is harmless for struct fields (matched case-insensitively
// via tags) but corrupts map keys like the resource-type names in Columns
// ("AWS::S3::Bucket" became "aws::s3::bucket" on round-trip, so lookups missed
// and duplicate entries accumulated). yaml.v3 preserves map-key case.
type Config struct {
	// Version marks the current scope-aware config schema. Version 0 means the
	// file predates explicit schema marking.
	Version int `yaml:"version,omitempty"`
	// Credentials define how AWS credentials are resolved. Their provider
	// payloads are non-sensitive; runtime STS credentials are never persisted.
	Credentials []Credential `yaml:"credentials,omitempty"`
	// RegionScopes are the browsable single-region AWS scopes.
	RegionScopes []RegionScope `yaml:"regionScopes,omitempty"`
	// GroupScopes are named collections of RegionScopes browsed together.
	GroupScopes []GroupScope `yaml:"groupScopes,omitempty"`
	// ScopeAliasReservations preserves the first-come-first-served namespace
	// shared by RegionScope and GroupScope aliases.
	ScopeAliasReservations []ScopeAliasReservation `yaml:"scopeAliasReservations,omitempty"`
	// ActiveScope is the resumable target/type selected by the user.
	ActiveScope ActiveScope `yaml:"activeScope,omitempty"`
	// ResourceTypeAliases maps command-palette aliases to CloudFormation type
	// names. Command aliases are validated by the caller, which owns that
	// vocabulary.
	ResourceTypeAliases map[string]string `yaml:"resourceTypeAliases,omitempty"`
	// BulkWarnings supplies the initial defaults for each prefetch/export batch.
	BulkWarnings BulkWarningSettings `yaml:"bulkWarnings,omitempty"`
	// Delete supplies defaults for marked-row delete batches.
	Delete DeleteSettings `yaml:"delete,omitempty"`
	// Columns is the user's ordered column selection per resource type, keyed by
	// the CloudFormation type name (e.g. "AWS::S3::Bucket"). Order is display
	// order. Absent types fall back to the caller's defaults.
	Columns map[string][]string `yaml:"columns,omitempty"`
	// Keybindings is an optional override layer for the global key bindings,
	// keyed by action name (e.g. "refresh") -> the list of key strings that
	// should trigger it (e.g. ["r", "R"]). Nil/unset means use the built-in
	// defaults; the caller (cmd/a1s keyMap.withOverrides) ignores unknown action
	// names and empty key lists, so a partial or stale config can only widen, not
	// break, the defaults. yaml.v3 (not viper) preserves action-name key case.
	Keybindings map[string][]string `yaml:"keybindings,omitempty"`
	// Theme is an optional override of the TUI color palette. Unset (or any unset
	// field within it) keeps the built-in defaults, so a config with no theme:
	// section renders byte-identically to one before this field existed. The
	// caller (cmd/a1s applyTheme) overrides only the non-empty ANSI16 fields at
	// startup, so a partial theme widens, not breaks, the defaults.
	Theme Theme `yaml:"theme,omitempty"`
	// Fetch tunes the paged-prefetch + detail fan-out behaviour of the resource
	// browser. Zero fields fall back to defaultFetchConfig via FetchConfig().
	Fetch FetchSettings `yaml:"fetch"`
}

type CredentialID string
type RegionScopeID string
type GroupScopeID string

type CredentialProviderKind string

const (
	CurrentConfigVersion = 3

	CredentialProviderSDKProfile      CredentialProviderKind = "sdkProfile"
	CredentialProviderSSORegistration CredentialProviderKind = "ssoRegistration"
	CredentialProviderSSORole         CredentialProviderKind = "ssoRole"
	CredentialProviderAssumeRole      CredentialProviderKind = "assumeRole"
)

type Credential struct {
	ID              CredentialID                       `yaml:"id"`
	Alias           string                             `yaml:"alias,omitempty"`
	Provider        CredentialProviderKind             `yaml:"provider"`
	SDKProfile      *SDKProfileCredentialProvider      `yaml:"sdkProfile,omitempty"`
	SSORegistration *SSORegistrationCredentialProvider `yaml:"ssoRegistration,omitempty"`
	SSORole         *SSORoleCredentialProvider         `yaml:"ssoRole,omitempty"`
	AssumeRole      *AssumeRoleCredentialProvider      `yaml:"assumeRole,omitempty"`
}

type SDKProfileCredentialProvider struct {
	Profile string `yaml:"profile,omitempty"`
}

type SSORegistrationCredentialProvider struct {
	StartURL string `yaml:"startUrl"`
	Region   string `yaml:"region"`
}

type SSORoleCredentialProvider struct {
	RegistrationCredentialID CredentialID `yaml:"registrationCredentialId"`
	AccountID                string       `yaml:"accountId"`
	AccountName              string       `yaml:"accountName,omitempty"`
	RoleName                 string       `yaml:"roleName"`
}

type AssumeRoleCredentialProvider struct {
	SourceCredentialID CredentialID    `yaml:"sourceCredentialId"`
	RoleARN            string          `yaml:"roleArn"`
	SessionName        string          `yaml:"sessionName,omitempty"`
	ExternalID         string          `yaml:"externalId,omitempty"`
	Policy             string          `yaml:"policy,omitempty"`
	SourceIdentity     string          `yaml:"sourceIdentity,omitempty"`
	SerialNumber       string          `yaml:"serialNumber,omitempty"`
	Tags               []CredentialTag `yaml:"tags,omitempty"`
	TransitiveTagKeys  []string        `yaml:"transitiveTagKeys,omitempty"`
	DurationSeconds    int32           `yaml:"durationSeconds,omitempty"`
}

type CredentialTag struct {
	Key   string `yaml:"key"`
	Value string `yaml:"value"`
}

type RegionScope struct {
	ID           RegionScopeID `yaml:"id"`
	Alias        string        `yaml:"alias,omitempty"`
	CredentialID CredentialID  `yaml:"credentialId"`
	Region       string        `yaml:"region"`
}

type GroupScope struct {
	ID             GroupScopeID    `yaml:"id"`
	Alias          string          `yaml:"alias,omitempty"`
	RegionScopeIDs []RegionScopeID `yaml:"regionScopeIds"`
}

type AliasOwnerKind string

const (
	AliasOwnerRegionScope AliasOwnerKind = "regionScope"
	AliasOwnerGroupScope  AliasOwnerKind = "groupScope"
)

type ScopeAliasReservation struct {
	Alias     string         `yaml:"alias"`
	OwnerKind AliasOwnerKind `yaml:"ownerKind"`
	OwnerID   string         `yaml:"ownerId"`
}

type ScopeKind string

const (
	ScopeKindRegion ScopeKind = "region"
	ScopeKindGroup  ScopeKind = "group"
)

type ActiveScope struct {
	Kind         ScopeKind `yaml:"kind,omitempty"`
	ID           string    `yaml:"id,omitempty"`
	ResourceType string    `yaml:"resourceType,omitempty"`
}

type BulkWarningSettings struct {
	DismissedDefault    bool `yaml:"dismissedDefault"`
	InitialThreshold    int  `yaml:"initialThreshold"`
	ThresholdMultiplier int  `yaml:"thresholdMultiplier"`
}

type BulkWarningConfig struct {
	DismissedDefault    bool
	InitialThreshold    int
	ThresholdMultiplier int
}

type DeleteSettings struct {
	ParallelChunkSize          int  `yaml:"parallelChunkSize"`
	IgnoreFurtherErrorsDefault bool `yaml:"ignoreFurtherErrorsDefault"`
}

type DeleteConfig struct {
	ParallelChunkSize          int
	IgnoreFurtherErrorsDefault bool
}

// Theme is the optional, persisted override of the TUI color palette. Each field
// is a Lip Gloss ANSI16 color index ("0" through "15"); an empty field keeps
// the built-in default. The fields map onto the package-level palette vars in cmd/a1s/view.go:
// Accent (accentColor — the primary/highlight color and header background), Dim
// (dimColor — muted text and separators), Err (errColor — error status), and
// Crumb (crumbColor — the breadcrumb scope segments). Validation is the caller's
// job (cmd/a1s applyTheme ignores values outside the ANSI16 palette).
type Theme struct {
	Accent string `yaml:"accent,omitempty"`
	Dim    string `yaml:"dim,omitempty"`
	Err    string `yaml:"err,omitempty"`
	Crumb  string `yaml:"crumb,omitempty"`
}

// FetchSettings is the persisted form of the resource-browser fetch tuning.
// FetchConfig() resolves it into the consumed form — fetch.Config, defined in
// internal/fetch where the worker pool reads it (so the pool needs no dependency
// on this package).
type FetchSettings struct {
	PageSize       int     `yaml:"pageSize"`
	PrefetchPages  int     `yaml:"prefetchPages"`
	DetailFetchers int     `yaml:"detailFetchers"`
	Burst          int     `yaml:"burst"`
	RatePerSecond  float64 `yaml:"ratePerSecond"`
	// PrefetchAhead is how many list rows beyond the cursor the browser eagerly
	// pages in (ListResources pages). Zero falls back to defaultFetchConfig.
	PrefetchAhead int `yaml:"prefetchAhead"`
}

// DefaultConfig returns the materialized configuration written by reset flows.
// It preserves the existing zero-value effective behavior while making the
// current schema marker and runtime defaults explicit on disk.
func DefaultConfig() Config {
	fetchDefaults := (Config{}).FetchConfig()
	deleteDefaults := (Config{}).DeleteConfig()
	bulkDefaults := (Config{}).BulkWarningConfig()
	return Config{
		Version:             CurrentConfigVersion,
		ResourceTypeAliases: DefaultResourceTypeAliases(),
		Fetch: FetchSettings{
			PageSize:       fetchDefaults.PageSize,
			PrefetchPages:  fetchDefaults.PrefetchPages,
			DetailFetchers: fetchDefaults.DetailFetchers,
			Burst:          fetchDefaults.Burst,
			RatePerSecond:  fetchDefaults.RatePerSecond,
			PrefetchAhead:  fetchDefaults.PrefetchAhead,
		},
		Delete: DeleteSettings{
			ParallelChunkSize:          deleteDefaults.ParallelChunkSize,
			IgnoreFurtherErrorsDefault: deleteDefaults.IgnoreFurtherErrorsDefault,
		},
		BulkWarnings: BulkWarningSettings{
			DismissedDefault:    bulkDefaults.DismissedDefault,
			InitialThreshold:    bulkDefaults.InitialThreshold,
			ThresholdMultiplier: bulkDefaults.ThresholdMultiplier,
		},
	}
}

// DefaultResourceTypeAliases returns the resource aliases materialized into new
// and reset config files. The returned map is a copy so callers can freely edit
// it; after config is loaded, the persisted map is authoritative and may remove
// or override these defaults.
func DefaultResourceTypeAliases() map[string]string {
	return cloneStringMap(defaultResourceTypeAliases)
}

var defaultResourceTypeAliases = map[string]string{
	"buckets":              "AWS::S3::Bucket",
	"db-cluster-snapshots": "AWS::RDS::DBClusterSnapshot",
	"db-clusters":          "AWS::RDS::DBCluster",
	"db-instances":         "AWS::RDS::DBInstance",
	"db-snapshots":         "AWS::RDS::DBSnapshot",
	"ddb":                  "AWS::DynamoDB::Table",
	"dynamodb":             "AWS::DynamoDB::Table",
	"ebs":                  "AWS::EC2::Volume",
	"ebs-snapshots":        "AWS::EC2::Snapshot",
	"ebs-volumes":          "AWS::EC2::Volume",
	"ec2":                  "AWS::EC2::Instance",
	"ec2-instances":        "AWS::EC2::Instance",
	"ecr":                  "AWS::ECR::Repository",
	"ecs":                  "AWS::ECS::Cluster",
	"ecs-clusters":         "AWS::ECS::Cluster",
	"ecs-services":         "AWS::ECS::Service",
	"functions":            "AWS::Lambda::Function",
	"groups":               "AWS::IAM::Group",
	"igw":                  "AWS::EC2::InternetGateway",
	"instances":            "AWS::EC2::Instance",
	"key-aliases":          "AWS::KMS::Alias",
	"kms":                  "AWS::KMS::Key",
	"kms-aliases":          "AWS::KMS::Alias",
	"kms-keys":             "AWS::KMS::Key",
	"lambda":               "AWS::Lambda::Function",
	"log-groups":           "AWS::Logs::LogGroup",
	"logs":                 "AWS::Logs::LogGroup",
	"policies":             "AWS::IAM::ManagedPolicy",
	"queues":               "AWS::SQS::Queue",
	"rds":                  "AWS::RDS::DBInstance",
	"repos":                "AWS::ECR::Repository",
	"repositories":         "AWS::ECR::Repository",
	"roles":                "AWS::IAM::Role",
	"route-tables":         "AWS::EC2::RouteTable",
	"s3":                   "AWS::S3::Bucket",
	"security-groups":      "AWS::EC2::SecurityGroup",
	"sg":                   "AWS::EC2::SecurityGroup",
	"snapshots":            "AWS::EC2::Snapshot",
	"sns":                  "AWS::SNS::Topic",
	"sqs":                  "AWS::SQS::Queue",
	"subnets":              "AWS::EC2::Subnet",
	"tables":               "AWS::DynamoDB::Table",
	"task-defs":            "AWS::ECS::TaskDefinition",
	"topics":               "AWS::SNS::Topic",
	"users":                "AWS::IAM::User",
	"volumes":              "AWS::EC2::Volume",
	"vpcs":                 "AWS::EC2::VPC",
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// defaultFetchConfig is the fallback tuning used when config + flags leave a
// field unset. Conservative enough to stay well clear of CloudControl throttles.
func defaultFetchConfig() fetch.Config {
	return fetch.Config{
		PageSize:       25,
		PrefetchPages:  1,
		DetailFetchers: 8,
		Burst:          10,
		RatePerSecond:  10,
		PrefetchAhead:  100,
	}
}

// FetchConfig resolves the effective tuning: each unset (zero) field in the
// persisted settings is filled from defaultFetchConfig.
func (c Config) FetchConfig() fetch.Config {
	d := defaultFetchConfig()
	cfg := fetch.Config{
		PageSize:       c.Fetch.PageSize,
		PrefetchPages:  c.Fetch.PrefetchPages,
		DetailFetchers: c.Fetch.DetailFetchers,
		Burst:          c.Fetch.Burst,
		RatePerSecond:  c.Fetch.RatePerSecond,
		PrefetchAhead:  c.Fetch.PrefetchAhead,
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = d.PageSize
	}
	if cfg.PrefetchAhead <= 0 {
		cfg.PrefetchAhead = d.PrefetchAhead
	}
	if cfg.PrefetchPages < 0 {
		cfg.PrefetchPages = d.PrefetchPages
	}
	if cfg.DetailFetchers <= 0 {
		cfg.DetailFetchers = d.DetailFetchers
	}
	if cfg.Burst <= 0 {
		cfg.Burst = d.Burst
	}
	// Default anything that isn't a finite positive rate. Plain `<= 0` misses NaN
	// and +Inf (both `NaN <= 0` and `+Inf <= 0` are false), which would otherwise
	// leak straight into rate.NewLimiter — a NaN or unbounded rate silently defeats
	// the throttle avoidance the limiter exists for.
	if cfg.RatePerSecond <= 0 || math.IsNaN(cfg.RatePerSecond) || math.IsInf(cfg.RatePerSecond, 0) {
		cfg.RatePerSecond = d.RatePerSecond
	}
	return cfg
}

const (
	DefaultDeleteParallelChunkSize        = 5
	DefaultBulkWarningInitialThreshold    = 1000
	DefaultBulkWarningThresholdMultiplier = 10
	maxChainedAssumeRoleDurationSeconds   = int32(3600)
)

func defaultDeleteConfig() DeleteConfig {
	return DeleteConfig{
		ParallelChunkSize:          DefaultDeleteParallelChunkSize,
		IgnoreFurtherErrorsDefault: false,
	}
}

// DeleteConfig resolves delete-batch defaults. The ignore-further-errors default
// is intentionally copied as-is because both false and true are meaningful user
// choices; only a non-positive chunk size falls back to the built-in default.
func (c Config) DeleteConfig() DeleteConfig {
	d := defaultDeleteConfig()
	cfg := DeleteConfig{
		ParallelChunkSize:          c.Delete.ParallelChunkSize,
		IgnoreFurtherErrorsDefault: c.Delete.IgnoreFurtherErrorsDefault,
	}
	if cfg.ParallelChunkSize <= 0 {
		cfg.ParallelChunkSize = d.ParallelChunkSize
	}
	return cfg
}

func defaultBulkWarningConfig() BulkWarningConfig {
	return BulkWarningConfig{
		DismissedDefault:    false,
		InitialThreshold:    DefaultBulkWarningInitialThreshold,
		ThresholdMultiplier: DefaultBulkWarningThresholdMultiplier,
	}
}

// BulkWarningConfig resolves the initial prompt thresholds for each prefetch or
// export batch. DismissedDefault is copied as-is because false is meaningful.
func (c Config) BulkWarningConfig() BulkWarningConfig {
	d := defaultBulkWarningConfig()
	cfg := BulkWarningConfig{
		DismissedDefault:    c.BulkWarnings.DismissedDefault,
		InitialThreshold:    c.BulkWarnings.InitialThreshold,
		ThresholdMultiplier: c.BulkWarnings.ThresholdMultiplier,
	}
	if cfg.InitialThreshold <= 0 {
		cfg.InitialThreshold = d.InitialThreshold
	}
	if cfg.ThresholdMultiplier <= 1 {
		cfg.ThresholdMultiplier = d.ThresholdMultiplier
	}
	return cfg
}

func (t ActiveScope) Complete() bool {
	return (t.Kind == ScopeKindRegion || t.Kind == ScopeKindGroup) &&
		t.ID != "" &&
		t.ResourceType != ""
}

func (c Config) ActiveScopeComplete() bool {
	return c.ActiveScope.Complete()
}

// ValidateV3 returns deterministic, human-readable v3 config issues.
func (c Config) ValidateV3(builtinCommandAliases []string) []string {
	_, issues := c.ScopeIndex(builtinCommandAliases)
	return issues
}

// Creds holds sensitive material persisted to credentials.yaml (mode 0600).
// This is the future keychain/encryption boundary: swapping CredStore for a
// keychain-backed implementation should touch nothing outside this file.
type Creds struct {
	SSORegistrations map[CredentialID]SSOCreds `yaml:"ssoRegistrations,omitempty"`
}

func (c Creds) IsZero() bool {
	return len(c.SSORegistrations) == 0
}

type SSOCreds struct {
	ClientID            string    `yaml:"clientId"`
	ClientSecret        string    `yaml:"clientSecret"`
	RegistrationExpires time.Time `yaml:"registrationExpires"`
	AccessToken         string    `yaml:"accessToken"`
	RefreshToken        string    `yaml:"refreshToken"`
	TokenExpires        time.Time `yaml:"tokenExpires"`
}

func (c SSOCreds) IsZero() bool {
	return c.ClientID == "" &&
		c.ClientSecret == "" &&
		c.RegistrationExpires.IsZero() &&
		c.AccessToken == "" &&
		c.RefreshToken == "" &&
		c.TokenExpires.IsZero()
}

// Credential store errors are intentionally exported so startup and TUI flows can
// distinguish "prompt for a passphrase" from broken/corrupt files.
var (
	ErrCredentialsLocked              = errors.New("credentials are encrypted; passphrase required")
	ErrCredentialsNeedPassphrase      = errors.New("credentials passphrase required before saving sensitive material")
	ErrUnsupportedPlaintextCredential = errors.New("plaintext credentials are not supported; delete credentials.yaml or run \"a1s --reset-config\"")
)

// CredStore is the seam behind which sensitive material lives. fileCredStore
// stores non-empty credentials as an age-encrypted YAML payload and writes
// atomically with 0600 perms. A keychain-backed implementation can replace it
// without touching callers.
type CredStore interface {
	Load() (Creds, error)
	Save(Creds) error
	Encrypted() (bool, error)
	HasPassphrase() bool
	SetPassphrase(string) error
	Unlock(string) error
}

// Store wires the non-sensitive config (yaml.v3) and the sensitive CredStore
// together so the rest of the program can persist either independently.
type Store struct {
	dir   string
	Creds CredStore
}

// Dir resolves the directory holding config.yaml + credentials.yaml.
// Precedence: explicit override > os.UserConfigDir()/a1s. os.UserConfigDir
// resolves $XDG_CONFIG_HOME (or ~/.config) on Unix and the platform-appropriate
// location on macOS (~/Library/Application Support) and Windows (%AppData%), so
// the path ports correctly rather than hardcoding the Unix env var.
func Dir(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "a1s"), nil
}

// NewStore prepares a Store rooted at dir, creating the directory if needed.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}
	return &Store{
		dir:   dir,
		Creds: &fileCredStore{dir: dir},
	}, nil
}

// configPath is the non-sensitive config file path.
func (s *Store) configPath() string { return filepath.Join(s.dir, "config.yaml") }

// LoadConfig reads config.yaml into a Config via yaml.v3. A missing file is not
// an error; it yields a materialized current-default config. Existing files must
// use the current v3 schema. yaml.v3 (not viper) is used so map keys — notably
// the resource-type names in Columns — keep their exact case.
func (s *Store) LoadConfig() (Config, error) {
	data, err := os.ReadFile(s.configPath())
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return Config{}, unsupportedConfigVersionError(0)
	}
	var marker struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal(data, &marker); err != nil {
		return Config{}, fmt.Errorf("parse config version: %w", err)
	}
	if marker.Version != CurrentConfigVersion {
		return Config{}, unsupportedConfigVersionError(marker.Version)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

func unsupportedConfigVersionError(version int) error {
	return fmt.Errorf("unsupported config schema version %d; this build requires version %d. Run \"a1s --reset-config\" to write fresh defaults, or manually convert config.yaml to the v3 scope schema", version, CurrentConfigVersion)
}

// SaveConfig writes the non-sensitive config back to config.yaml via yaml.v3.
func (s *Store) SaveConfig(cfg Config) error {
	if cfg.Version == 0 {
		cfg.Version = CurrentConfigVersion
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.WriteFile(s.configPath(), data, 0o644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// fileCredStore persists Creds to credentials.yaml with 0600 perms.
type fileCredStore struct {
	dir        string
	passphrase string
}

func (f *fileCredStore) path() string { return filepath.Join(f.dir, "credentials.yaml") }

type encryptedCredsFile struct {
	Version int    `yaml:"version"`
	Age     string `yaml:"age"`
}

const encryptedCredsFileVersion = 1

func (f *fileCredStore) Load() (Creds, error) {
	var creds Creds
	data, err := os.ReadFile(f.path())
	if err != nil {
		if os.IsNotExist(err) {
			return creds, nil
		}
		return creds, fmt.Errorf("read credentials: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return creds, nil
	}
	var encrypted encryptedCredsFile
	if err := yaml.Unmarshal(data, &encrypted); err != nil {
		return creds, fmt.Errorf("parse credentials envelope: %w", err)
	}
	if encrypted.Age != "" {
		if f.passphrase == "" {
			return creds, ErrCredentialsLocked
		}
		plain, err := decryptCredsPayload(encrypted.Age, f.passphrase)
		if err != nil {
			return creds, fmt.Errorf("decrypt credentials: %w", err)
		}
		if err := yaml.Unmarshal(plain, &creds); err != nil {
			return creds, fmt.Errorf("parse decrypted credentials: %w", err)
		}
		return creds, nil
	}
	if err := yaml.Unmarshal(data, &creds); err != nil {
		return creds, fmt.Errorf("parse credentials: %w", err)
	}
	if !creds.IsZero() {
		return Creds{}, ErrUnsupportedPlaintextCredential
	}
	return creds, nil
}

// Encrypted reports whether credentials.yaml contains an encrypted payload.
func (f *fileCredStore) Encrypted() (bool, error) {
	data, err := os.ReadFile(f.path())
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read credentials: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return false, nil
	}
	var encrypted encryptedCredsFile
	if err := yaml.Unmarshal(data, &encrypted); err != nil {
		return false, fmt.Errorf("parse credentials envelope: %w", err)
	}
	return encrypted.Age != "", nil
}

func (f *fileCredStore) HasPassphrase() bool {
	return f.passphrase != ""
}

func (f *fileCredStore) SetPassphrase(passphrase string) error {
	if _, err := age.NewScryptRecipient(passphrase); err != nil {
		return err
	}
	f.passphrase = passphrase
	return nil
}

func (f *fileCredStore) Unlock(passphrase string) error {
	if err := f.SetPassphrase(passphrase); err != nil {
		return err
	}
	if encrypted, err := f.Encrypted(); err != nil {
		f.passphrase = ""
		return err
	} else if encrypted {
		if _, err := f.Load(); err != nil {
			f.passphrase = ""
			return err
		}
	}
	return nil
}

// Save writes credentials atomically and with 0600 perms from the start. Non-empty
// credentials are first age-encrypted with the in-memory passphrase; zero-value
// credentials deliberately remain plaintext/empty so reset and fresh installs do
// not require a passphrase.
func (f *fileCredStore) Save(creds Creds) error {
	data, err := f.marshalCreds(creds)
	if err != nil {
		return err
	}
	return f.writeAtomically(data)
}

func (f *fileCredStore) marshalCreds(creds Creds) ([]byte, error) {
	if creds.IsZero() {
		return yaml.Marshal(creds)
	}
	if f.passphrase == "" {
		return nil, ErrCredentialsNeedPassphrase
	}
	plain, err := yaml.Marshal(creds)
	if err != nil {
		return nil, fmt.Errorf("encode credentials: %w", err)
	}
	encrypted, err := encryptCredsPayload(plain, f.passphrase)
	if err != nil {
		return nil, err
	}
	data, err := yaml.Marshal(encryptedCredsFile{
		Version: encryptedCredsFileVersion,
		Age:     encrypted,
	})
	if err != nil {
		return nil, fmt.Errorf("encode credentials envelope: %w", err)
	}
	return data, nil
}

func (f *fileCredStore) writeAtomically(data []byte) error {
	tmp, err := os.CreateTemp(f.dir, "credentials-*.yaml.tmp")
	if err != nil {
		return fmt.Errorf("create temp credentials: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once the rename succeeds; cleans up on any error path
	// os.CreateTemp already opens at 0600, but set it explicitly so the perms are
	// guaranteed regardless of the process umask.
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp credentials: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write credentials: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync credentials: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close credentials: %w", err)
	}
	if err := os.Rename(tmpName, f.path()); err != nil {
		return fmt.Errorf("rename credentials: %w", err)
	}
	return nil
}

func encryptCredsPayload(plain []byte, passphrase string) (string, error) {
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	armored := armor.NewWriter(&buf)
	w, err := age.Encrypt(armored, recipient)
	if err != nil {
		_ = armored.Close()
		return "", fmt.Errorf("encrypt credentials: %w", err)
	}
	if _, err := w.Write(plain); err != nil {
		_ = w.Close()
		_ = armored.Close()
		return "", fmt.Errorf("encrypt credentials: %w", err)
	}
	if err := w.Close(); err != nil {
		_ = armored.Close()
		return "", fmt.Errorf("encrypt credentials: %w", err)
	}
	if err := armored.Close(); err != nil {
		return "", fmt.Errorf("armor credentials: %w", err)
	}
	return buf.String(), nil
}

func decryptCredsPayload(encrypted, passphrase string) ([]byte, error) {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(armor.NewReader(strings.NewReader(encrypted)), identity)
	if err != nil {
		return nil, err
	}
	plain, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read decrypted credentials: %w", err)
	}
	return plain, nil
}

// TokenSkew is the safety margin treated as "already expired": a token within
// this window of its expiry is refreshed early, so we never race the server
// clock and present a token that expires mid-request.
const TokenSkew = time.Minute

// TokenValidFor reports whether the SSO token for id is present and unexpired.
func (c Creds) TokenValidFor(id CredentialID) bool {
	sso, ok := c.SSORegistrations[id]
	return ok && sso.TokenValid()
}

// TokenValid reports whether this SSO credential set is present and unexpired.
func (c SSOCreds) TokenValid() bool {
	return c.tokenValidAt(time.Now())
}

func (c SSOCreds) tokenValidAt(now time.Time) bool {
	return c.AccessToken != "" &&
		c.RefreshToken != "" &&
		!c.TokenExpires.IsZero() &&
		now.Add(TokenSkew).Before(c.TokenExpires)
}

// ClientRegistrationValidFor reports whether id has a usable OIDC client
// registration.
func (c Creds) ClientRegistrationValidFor(id CredentialID) bool {
	sso, ok := c.SSORegistrations[id]
	return ok && sso.ClientRegistrationValid()
}

// ClientRegistrationValid reports whether this SSO credential set has a usable
// OIDC client registration.
func (c SSOCreds) ClientRegistrationValid() bool {
	return c.registrationValidAt(time.Now())
}

func (c SSOCreds) registrationValidAt(now time.Time) bool {
	return c.ClientID != "" &&
		c.ClientSecret != "" &&
		!c.RegistrationExpires.IsZero() &&
		now.Before(c.RegistrationExpires)
}

// Clone returns a deep copy of the config via its YAML form, the same encoding
// persistence uses. Mutation flows snapshot the config before optimistic edits
// so a failed validation can restore it exactly; the round-trip stays a correct
// deep copy automatically as fields are added.
func (c Config) Clone() (Config, error) {
	raw, err := yaml.Marshal(c)
	if err != nil {
		return Config{}, err
	}
	var out Config
	if err := yaml.Unmarshal(raw, &out); err != nil {
		return Config{}, err
	}
	return out, nil
}
