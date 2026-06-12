// Package config holds the non-sensitive application configuration and the
// sensitive credential store, split into two persisted files by sensitivity
// (config.yaml and credentials.yaml). This split is a deliberate security
// boundary: swapping CredStore for a keychain or encrypted-file backend
// should touch nothing outside this package.
//
// Source layout: this file owns the persisted type definitions and the small
// derived predicates on them. Defaults live in defaults.go, settings
// resolution in settings.go, config.yaml persistence in store.go, the scope
// index in contexts.go (tag-scope indexing in tag_scope_index.go), and the
// credential value types, store, and encryption in creds.go, credstore.go,
// and credcrypto.go.
package config

import (
	"gopkg.in/yaml.v3"
)

// Config holds non-sensitive configuration persisted to config.yaml.
//
// Persistence uses yaml.v3 directly (not viper) because viper lowercases every
// key it manages. That is harmless for struct fields (matched case-insensitively
// via tags) but corrupts map keys like the resource-type names in Views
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
	// TagScopes are the persisted tag-query scopes (third scope kind, v1.2): a
	// base (exactly one RegionScope or one GroupScope) plus a tag filter in
	// the Resource Groups Tagging API's native shape.
	TagScopes []TagScope `yaml:"tagScopes,omitempty"`
	// ScopeAliasReservations preserves the first-come-first-served namespace
	// shared by RegionScope, GroupScope, and TagScope aliases.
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
	// S3 supplies the S3 object-browser tuning (the object-view size cap). Zero
	// fields fall back to the built-in defaults via S3Config().
	S3 S3Settings `yaml:"s3,omitempty"`
	// Views is the user's per-resource-type view definition (k9s views.yaml
	// style), keyed by the CloudFormation type name (e.g. "AWS::S3::Bucket").
	// Absent types fall back to the caller's defaults. Replaces the former bare
	// columns map (pre-release schema break; an old columns: key is ignored).
	Views map[string]View `yaml:"views,omitempty"`
	// Keybindings is an optional override layer for the global key bindings,
	// keyed by action name (e.g. "refresh") -> the list of key strings that
	// should trigger it (e.g. ["r", "R"]). Nil/unset means use the built-in
	// defaults; the caller (cmd/a1s keyMap.withOverrides) ignores unknown action
	// names and empty key lists, so a partial or stale config can only widen, not
	// break, the defaults. yaml.v3 (not viper) preserves action-name key case.
	Keybindings map[string][]string `yaml:"keybindings,omitempty"`
	// Skin selects a named color skin (k9s parity): a built-in name or a
	// <config-dir>/themes/<name>.yaml document. Resolution layers in the
	// caller (cmd/a1s) are built-in defaults ← skin ← the inline Theme block
	// below. Empty, unknown, or unreadable names keep the layer below, so a
	// stale skin reference widens, not breaks, the defaults — and an absent
	// skin renders byte-identically to one before this field existed.
	Skin string `yaml:"skin,omitempty"`
	// Theme is an optional inline override of the TUI color palette — the
	// final layer over the skin. Unset (or any unset field within it) keeps
	// the layer below, so a config with no theme: section renders
	// byte-identically to one before this field existed. The caller (cmd/a1s
	// paletteForTheme) overrides only the non-empty valid fields, so a
	// partial theme widens, not breaks, the defaults.
	Theme Theme `yaml:"theme,omitempty"`
	// Fetch tunes the paged-prefetch + detail fan-out behaviour of the resource
	// browser. Zero fields fall back to defaultFetchConfig via FetchConfig().
	Fetch FetchSettings `yaml:"fetch"`
	// Metrics is the user-extensible metrics-pane section: per-type named views
	// that override/extend the built-in catalog, and free-standing custom
	// CloudWatch views opened with `:metrics <name>`. The zero value means
	// "built-ins only" — the section never needs to exist, and runtime
	// resolution is always built-ins ← this section, so an absent key (or an
	// absent type within it) gets full built-in behavior. yaml.v3 (not viper)
	// preserves the CloudFormation type-name key case.
	Metrics MetricsSettings `yaml:"metrics,omitempty"`
	// ReadOnly gates the AWS-mutating entry points (create/edit/delete) behind
	// a status notice while leaving browsing, export, and prefetch untouched
	// (those don't mutate AWS). The --readonly CLI flag overrides this value
	// for the session without persisting it.
	ReadOnly bool `yaml:"readOnly,omitempty"`
}

// View is one resource type's persisted table definition, mirroring a k9s
// views.yaml entry. The zero value means "no customization" (built-in default
// columns, arrival row order).
type View struct {
	// Columns is the ordered display column selection. Entries are
	// CloudFormation property names, the synthetic origin metadata columns
	// (AccountID, Region), or tag columns ("tag:Key").
	Columns []string `yaml:"columns,omitempty"`
	// SortColumn persists the local table sort as "Column:asc" or
	// "Column:desc" (k9s sortColumn syntax over a1s column names; a tag
	// column composes as "tag:Key:desc"). Empty means arrival order.
	SortColumn string `yaml:"sortColumn,omitempty"`
}

// Empty reports whether the view carries no customization, so SetView can
// drop the entry instead of persisting a blank stub.
func (v View) Empty() bool {
	return len(v.Columns) == 0 && v.SortColumn == ""
}

// View returns the persisted view definition for typeName, or the zero View
// when the type has no entry.
func (c Config) View(typeName string) View {
	return c.Views[typeName]
}

// SetView stores v as typeName's view definition, initializing the map on
// first write and deleting the entry when v is empty.
func (c *Config) SetView(typeName string, v View) {
	if v.Empty() {
		delete(c.Views, typeName)
		return
	}
	if c.Views == nil {
		c.Views = make(map[string]View)
	}
	c.Views[typeName] = v
}

type CredentialID string
type RegionScopeID string
type GroupScopeID string
type TagScopeID string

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
	// Accent optionally overrides the theme accent color while a scope backed
	// by this credential is the active target (a visual guard rail, e.g. red
	// for production credentials). A scope's own accent wins over its
	// credential's. Empty or invalid values are ignored (theme.ValidColor).
	Accent string `yaml:"accent,omitempty"`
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
	// Accent optionally overrides the theme accent color while this scope is
	// the active target; it wins over the credential's accent. Empty or
	// invalid values are ignored (theme.ValidColor).
	Accent string `yaml:"accent,omitempty"`
}

type GroupScope struct {
	ID             GroupScopeID    `yaml:"id"`
	Alias          string          `yaml:"alias,omitempty"`
	RegionScopeIDs []RegionScopeID `yaml:"regionScopeIds"`
	// Accent optionally overrides the theme accent color while this group is
	// the active target. Member scope/credential accents do not apply to the
	// group as a whole.
	Accent string `yaml:"accent,omitempty"`
}

// TagFilterEntry is one tag filter in the Resource Groups Tagging API's
// native shape: a key plus zero or more values. Entries AND together across
// keys, a key's values OR together, and a key with no values means "the tag
// exists with any value".
type TagFilterEntry struct {
	Key    string   `yaml:"key"`
	Values []string `yaml:"values,omitempty"`
}

// TagScope is a persisted tag-query scope. The base is exactly one
// RegionScope or one GroupScope; a group base fans the query out per member
// region. Its alias joins the shared browse-target namespace, but tag scopes
// are not valid `<type> <scope>` palette targets in v1 (per-type drill is a
// designed fast-follow).
type TagScope struct {
	ID                TagScopeID    `yaml:"id"`
	Alias             string        `yaml:"alias,omitempty"`
	BaseRegionScopeID RegionScopeID `yaml:"baseRegionScopeId,omitempty"`
	BaseGroupScopeID  GroupScopeID  `yaml:"baseGroupScopeId,omitempty"`
	// Filters is the tag query; at least one entry is required.
	Filters []TagFilterEntry `yaml:"filters"`
	// Accent optionally overrides the theme accent color while this tag scope
	// is the active target. Like a group, base scope/credential accents do
	// not apply. Empty or invalid values are ignored (theme.ValidColor).
	Accent string `yaml:"accent,omitempty"`
}

type AliasOwnerKind string

const (
	AliasOwnerRegionScope AliasOwnerKind = "regionScope"
	AliasOwnerGroupScope  AliasOwnerKind = "groupScope"
	AliasOwnerTagScope    AliasOwnerKind = "tagScope"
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
	// ScopeKindTag names a tag-query scope in the shared alias namespace.
	// Tag scopes are not resumable ActiveScope kinds yet (activation opens
	// the mixed results surface, not a per-type table; that work follows).
	ScopeKindTag ScopeKind = "tag"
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

// S3Settings is the persisted form of the S3 object-browser tuning. S3Config()
// resolves it into the consumed form, filling unset (zero) fields from the
// built-in defaults — currently only the object-view size cap (maxViewBytes).
type S3Settings struct {
	// MaxViewBytes caps the object the `o` viewer will fetch and render inline.
	// Objects larger than this are refused with a status hint to export instead.
	// Zero falls back to DefaultS3MaxViewBytes (5 MiB).
	MaxViewBytes int64 `yaml:"maxViewBytes,omitempty"`
}

type S3Config struct {
	MaxViewBytes int64
}

// Theme is the optional, persisted inline override of the TUI color palette —
// the final layer over the selected skin. Each field is a color token (an
// ANSI index "0"-"255", hex "#rrggbb"/"#rgb", or "default" for the terminal
// default); an empty field keeps the layer below. The fields map onto the
// theme.Palette fields of the same name: Accent (the primary/highlight
// color), Dim (muted text and separators), Err (error status), and Crumb (the
// breadcrumb scope segments). Validation is the caller's job (cmd/a1s
// paletteForTheme ignores invalid values field-wise).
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
