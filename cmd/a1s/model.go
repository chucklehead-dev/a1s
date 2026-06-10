package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"log"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
	appruntime "github.com/chucklehead-dev/a1s/internal/runtime"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
	"github.com/chucklehead-dev/a1s/internal/typecache"
)

// screen identifies the active full-screen view.
type screen int

const (
	screenResourceType screen = iota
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

	aws                 *awsSession
	browseRegionScopeID config.RegionScopeID
	contextIndex        config.ScopeIndex
	contextIssues       []string
	contextRuntime      *contextRuntime
	contextTableReturn  contextTableReturn
	activeTarget        config.ScopeRef
	activeRegionScope   *resourceContextRuntime
	activeGroupScopeID  config.GroupScopeID
	activeGroupMembers  []*resourceContextRuntime
	groupBrowse         groupBrowse
	store               *config.Store
	cfg                 config.Config
	creds               config.Creds
	typeCache           map[string][]list.Item
	browse              browse.Component  // the browse cluster (internal/app/browse): session caches + deps
	mutate              mutate.Component  // the mutate cluster (internal/app/mutate): write-flow state + deps
	typeStore           *typecache.Cache  // persistent (user cache dir) type-description cache; nil = disabled (tests)
	scopeStore          *scopecache.Cache // persistent (user cache dir) types-per-(account,region) cache; nil = disabled (tests)
	fetch               *fetch.Fetcher
	gen                 int       // current browse generation, for stale-result rejection
	providers           providers // test seam for AWS loader construction; zero value = production wiring
	styles              Styles

	help          help.Model
	status        string
	spinner       spinner.Model
	spinnerActive bool

	resourceType     resourceTypeScreen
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
		state:      screenResourceType,
		store:      rt.Store,
		cfg:        cfg,
		creds:      rt.Creds,
		typeCache:  make(map[string][]list.Item),
		typeStore:  rt.TypeStore,
		scopeStore: rt.ScopeStore,
		fetch:      rt.Fetcher,
		help:       help.New(),
		spinner:    sp,
		styles:     theme.FromPalette(active),
	}
	m.help.Styles.ShortKey = hotkeyLabelStyle
	m.help.Styles.FullKey = hotkeyLabelStyle
	m.help.Styles.ShortDesc = hotkeyDescStyle
	m.help.Styles.FullDesc = hotkeyDescStyle
	if m.fetch == nil {
		m.fetch = fetch.New(rt.FetchConfig)
		m.fetch.SetOnPanic(logFetchPanic)
	}
	m.mutate = mutate.New(mutate.Options{
		Types:        rt.TypeStore,
		Delete:       cfg.DeleteConfig(),
		BulkWarnings: cfg.BulkWarningConfig(),
	})
	m.browse = browse.New(browse.Options{
		Fetch:    m.fetch,
		FetchCfg: rt.FetchConfig,
		Prefetch: rt.PrefetchState,
		Keys:     appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles:   m.styles,
	})
	m.contextIndex, m.contextIssues = cfg.ScopeIndex(builtinCommandAliases())
	if len(m.contextIssues) == 0 {
		m.contextRuntime = newContextRuntime(m.contextIndex, newContextCredentialResolver(m.contextIndex, m.creds))
	}
	m.resourceType = newResourceTypeScreen()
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
	wait := browse.WaitForDetail(m.fetch.Results())

	return tea.Batch(wait, func() tea.Msg { return resumeSessionMsg{} })
}

// resumeSessionMsg is fired from Init to route startup into a resumable active
// target, the credential table, or the scope table.
type resumeSessionMsg struct{}
