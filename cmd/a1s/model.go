package main

import (
	"log"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/prefetchstate"
	"github.com/chucklehead-dev/a1s/internal/props"
	appruntime "github.com/chucklehead-dev/a1s/internal/runtime"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// screen identifies the active full-screen view.
type screen int

const (
	screenDeviceAuth screen = iota
	screenResourceType
	screenResourceList
	screenResourceDetail
	screenContextTable

	// screenEnd marks the end of the enum for registry-completeness tests; keep
	// it last when adding screens.
	screenEnd
)

// overlayKind identifies a modal picker layered over the resource browser.
type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayTypePalette
	overlayResourceFilter
	overlayColumns
	overlayGroupedErrors
	overlayDeleteError
	overlayCreateTarget
	overlayContextTable
	overlaySaveExport
	overlayPrefetchWarning
	overlayConfirm
	overlayError
	overlayCredentialPrompt
	overlayCredentialEncryption

	// overlayKindEnd marks the end of the enum for registry-completeness tests;
	// keep it last when adding overlays.
	overlayKindEnd
)

type model struct {
	state   screen
	overlay overlayKind

	width, height int

	aws                         *awsSession
	browseRegionScopeID         config.RegionScopeID
	contextIndex                config.ScopeIndex
	contextIssues               []string
	contextRuntime              *contextRuntime
	contextTableReturnState     screen
	contextTableReturnSet       bool
	activeTarget                config.ScopeRef
	activeRegionScope           *resourceContextRuntime
	activeGroupScopeID          config.GroupScopeID
	activeGroupMembers          []*resourceContextRuntime
	deviceAuthSso               *ssoClient
	deviceAuthSSORegistrationID config.CredentialID
	deviceAuthReturnState       screen
	groupListingErrors          []listingError
	groupPageLoads              int
	deleteBatch                 deleteBatchState
	deleteBatchSeq              int
	store                       *config.Store
	cfg                         config.Config
	creds                       config.Creds
	typeCache                   map[string][]list.Item
	schemaCache                 map[string][]string          // scopeKey/typeName -> available column names
	listCache                   map[string]*listCacheEntry   // scopeKey/typeName -> paged ListResources rows
	createSchemaCache           map[string]createSchemaEntry // scopeKey/typeName -> raw+parsed schema for create/edit
	typeStore                   *typecache.Cache             // persistent (user cache dir) type-description cache; nil = disabled (tests)
	scopeStore                  *scopecache.Cache            // persistent (user cache dir) types-per-(account,region) cache; nil = disabled (tests)
	prefetchState               *prefetchstate.Store         // persistent (user cache dir) set of types needing detail prefetch; nil = disabled (tests) ⇒ prefetch all
	fetchCfg                    fetch.Config
	fetch                       *fetch.Fetcher
	gen                         int       // current browse generation, for stale-result rejection
	providers                   providers // test seam for AWS loader construction; zero value = production wiring
	styles                      Styles

	help          help.Model
	keys          keyMap
	status        string
	spinner       spinner.Model
	spinnerActive bool

	deviceAuth       deviceAuthScreen
	resourceType     resourceTypeScreen
	resourceFilter   resourceFilterScreen
	resourceList     resourceListScreen
	resourceDtl      resourceDetailScreen
	columnPicker     columnPickerScreen
	groupedErrs      groupedErrorsScreen
	deleteError      deleteErrorScreen
	createTarget     createTargetScreen
	contextTable     contextTableScreen
	saveExport       saveExportScreen
	prefetchWarn     prefetchWarningScreen
	confirm          confirmScreen
	errorModal       errorModalScreen
	credentialPrompt credentialPromptScreen
	encryptionPrompt credentialEncryptionScreen

	// createSess / editSess are the in-flight create's / edit's transient state
	// (temp file, parsed schema, validated desired-state), spanning the $EDITOR
	// round-trips. Their zero values mean "no create/edit in progress".
	createSess createSession
	editSess   editSession
}

type listingError struct {
	GroupScopeID  config.GroupScopeID
	RegionScopeID config.RegionScopeID
	ResourceType  string
	Alias         string
	Region        string
	OccurredAt    time.Time
	Err           error
}

// createSchemaEntry caches a resource type's description: the raw schema JSON (for
// full validation), its parsed top-level subset (for the skeleton + CFN checks),
// and the provisioning type (NON_PROVISIONABLE gate / IMMUTABLE edit warning).
// Keyed by schemaKey (scopeKey/typeName); backed by the persistent typeStore.
type createSchemaEntry struct {
	raw          string
	parsed       props.CreateSchema
	provisioning string
}

// createSession holds the transient state of one create-in-$EDITOR flow. It
// persists across editor reopens (validation/submit errors annotate the file and
// relaunch) until the create is submitted or cancelled.
type createSession struct {
	active      bool // a create flow is in progress
	pending     bool // waiting on the schema load before the first editor launch
	typeName    string
	targetScope browseScope
	scopeKey    string
	path        string // temp file being edited (removed on every terminal path)
	schema      string // raw CFN schema (may be empty)
	parsed      props.CreateSchema
	desired     string // validated JSON DesiredState, set before the submit confirm
	lastHash    string // hash of the user body after the last errored reopen
}

func (s createSession) browseScope(fallback browseScope) browseScope {
	scope := s.targetScope
	if scope.empty() && s.scopeKey != "" {
		scope = browseScopeFromCacheKey(s.scopeKey)
	}
	return scope.withFallback(fallback)
}

// editSession holds the transient state of one edit-in-$EDITOR (update) flow,
// parallel to createSession. It additionally carries the resource identifier, the
// fetched current-state JSON (the patch baseline + diff "before"), the provisioning
// type (for the IMMUTABLE warning), and the computed RFC-6902 patch. It persists
// across editor reopens until the update is submitted or cancelled.
type editSession struct {
	active       bool // an edit flow is in progress
	pending      bool // waiting on the current-state + schema load before the first editor launch
	typeName     string
	ref          resourceRef
	scopeKey     string
	identifier   string
	path         string // temp file being edited (removed on every terminal path)
	schema       string // raw CFN schema (may be empty)
	parsed       props.CreateSchema
	provisioning string // CFN ProvisioningType (IMMUTABLE → delete+recreate warning)
	current      string // current-state JSON: patch baseline + diff "before"
	desired      string // validated desired-state JSON, set before the submit confirm
	patch        string // computed RFC-6902 patch, set before the submit confirm
	lastHash     string // hash of the user body after the last (re)presented content
}

func (s editSession) resourceRef(fallback browseScope) resourceRef {
	ref := s.ref
	if ref.identifier == "" {
		ref.identifier = s.identifier
	}
	if ref.scope.empty() && s.scopeKey != "" {
		ref.scope = browseScopeFromCacheKey(s.scopeKey)
	}
	return ref.withScopeFallback(fallback)
}

// listCacheEntry is the session cache of one (scope, type) pair's paginated
// ListResources results, so switching resource type via the ':' palette and back
// doesn't re-page from scratch. It stores ONLY raw list data — the identifiers,
// the parallel per-row raw ListResources Properties JSON, and the pagination
// cursor. It deliberately does NOT store rendered table rows: rows are re-derived
// from the live fetch cache on restore (see resourceListScreen.restore), so a
// detail that was refreshed/refetched while away is reflected, not frozen.
type listCacheEntry struct {
	ids       []string
	scopes    []browseScope
	listProps []string // parallel to ids; raw ListResources Properties JSON per row
	nextToken *string  // nil once pagination is complete
}

func newModel(st *config.Store, cfg config.Config, creds config.Creds) model {
	return newModelWithRuntime(appruntime.New(st, cfg, creds, appruntime.CacheOptions{
		FetchPanicHook: logFetchPanic,
	}))
}

func newModelWithRuntime(rt *appruntime.Runtime) model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot

	cfg := rt.Config
	if cfg.Columns == nil {
		cfg.Columns = make(map[string][]string)
	}

	m := model{
		state:             screenResourceType,
		store:             rt.Store,
		cfg:               cfg,
		creds:             rt.Creds,
		typeCache:         make(map[string][]list.Item),
		schemaCache:       make(map[string][]string),
		listCache:         make(map[string]*listCacheEntry),
		createSchemaCache: make(map[string]createSchemaEntry),
		typeStore:         rt.TypeStore,
		scopeStore:        rt.ScopeStore,
		prefetchState:     rt.PrefetchState,
		fetchCfg:          rt.FetchConfig,
		fetch:             rt.Fetcher,
		help:              help.New(),
		keys:              defaultKeyMap().withOverrides(cfg.Keybindings),
		spinner:           sp,
		styles:            stylesFromPalette(active),
	}
	m.help.Styles.ShortKey = hotkeyLabelStyle
	m.help.Styles.FullKey = hotkeyLabelStyle
	m.help.Styles.ShortDesc = hotkeyDescStyle
	m.help.Styles.FullDesc = hotkeyDescStyle
	if m.fetch == nil {
		m.fetch = fetch.New(m.fetchCfg)
		m.fetch.SetOnPanic(logFetchPanic)
	}
	m.contextIndex, m.contextIssues = cfg.ScopeIndex(builtinCommandAliases())
	if len(m.contextIssues) == 0 {
		m.contextRuntime = newContextRuntime(m.contextIndex, newContextCredentialResolver(m.contextIndex, m.creds))
	}
	m.deviceAuth = newDeviceAuthScreen()
	m.resourceType = newResourceTypeScreen()
	m.resourceFilter = newResourceFilterScreen()
	m.resourceList = newResourceListScreen()
	m.resourceDtl = newResourceDetailScreen()
	m.columnPicker = newColumnPickerScreen()
	m.groupedErrs = newGroupedErrorsScreen()
	m.deleteError = newDeleteErrorScreen()
	m.createTarget = newCreateTargetScreen()
	m.contextTable = newContextTableScreen()
	m.saveExport = newSaveExportScreen()
	m.prefetchWarn = newPrefetchWarningScreen()
	m.credentialPrompt = newCredentialPromptScreen()
	m.errorModal = newErrorModalScreen()
	m.encryptionPrompt = newCredentialEncryptionScreen()
	m.resourceType.showCommands(&m)
	if p, ok := rt.Dependencies.ModelProviders.(providers); ok {
		m.providers = p
	}
	return m
}

func logFetchPanic(id string, v any, stack []byte) {
	log.Printf("a1s: detail fetch panic id=%s: %v\n%s", id, v, stack)
}

// newModelWithProviders is newModel with an injected loader seam, for tests that
// need to drive AWS-touching flows hermetically. Production code uses newModel
// (zero-value providers ⇒ identical wiring).
func newModelWithProviders(st *config.Store, cfg config.Config, creds config.Creds, p providers) model {
	return newModelWithRuntime(appruntime.New(st, cfg, creds, appruntime.CacheOptions{
		FetchPanicHook: logFetchPanic,
		Dependencies: appruntime.Dependencies{
			ModelProviders: p,
		},
	}))
}

func (m model) Init() tea.Cmd {
	// Start draining streamed detail results immediately; the waiter is re-armed
	// on every delivery so one is always pending (examples/realtime pattern).
	wait := waitForDetail(m.fetch.Results())

	return tea.Batch(wait, func() tea.Msg { return resumeSessionMsg{} })
}

// resumeSessionMsg is fired from Init to route startup into a resumable active
// target, the credential table, or the scope table.
type resumeSessionMsg struct{}
