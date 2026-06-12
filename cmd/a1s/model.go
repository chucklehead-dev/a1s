package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/invoke"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/metrics"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
	svcecs "github.com/chucklehead-dev/a1s/internal/app/svc/ecs"
	svceks "github.com/chucklehead-dev/a1s/internal/app/svc/eks"
	svckinesiscomp "github.com/chucklehead-dev/a1s/internal/app/svc/kinesis"
	svcs3 "github.com/chucklehead-dev/a1s/internal/app/svc/s3"
	svcsecrets "github.com/chucklehead-dev/a1s/internal/app/svc/secrets"
	svcsfn "github.com/chucklehead-dev/a1s/internal/app/svc/sfn"
	svcsns "github.com/chucklehead-dev/a1s/internal/app/svc/sns"
	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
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
	// screenS3Browser is the S3 prefix-aware object browser opened by drilling
	// (enter) into an AWS::S3::Bucket row (service-wave slice 2, svc/s3 cluster).
	screenS3Browser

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
	overlayRelated
	overlayPeek
	overlayEventStream
	overlayMetrics
	overlayTagEditor
	overlaySession
	overlayInvoke
	overlayKinesisShards
	// overlayS3Object is the read-only S3 object viewer (o) / props detail (y)
	// layered over the S3 browser (service-wave slice 2, svc/s3 cluster).
	overlayS3Object
	// overlayS3FilePicker is the local-file picker for the S3 upload (U) flow.
	overlayS3FilePicker
	overlayHelp
	overlayDynamo
	overlaySQSPoll // SQS bounded-poll form + results modal
	// overlaySecretsReveal is the Secrets Manager value-reveal overlay
	// (confirm gate + fetch + display). The value is held in memory only
	// while this overlay is open; it is cleared on CloseReveal.
	overlaySecretsReveal
	overlaySNSPublish // SNS publish form + confirm modal
	overlayECSExec    // ECS exec modal: task/container resolver, confirm, plugin handoff
	// overlayFilePicker is the shared local-file picker for produce-from-file
	// (U) on the SQS / Kinesis / DynamoDB surfaces (feature (e)). One picker
	// flow, routed back to the originating surface by a target tag — the S3
	// upload picker (overlayS3FilePicker) predates it and keeps its own.
	overlayFilePicker
	// overlayEKS is the EKS kubeconfig + k9s handoff modal: confirm (cluster +
	// role), DescribeCluster, ephemeral-kubeconfig write, ExecProcess handoff.
	overlayEKS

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
	contextTableReturn  contextTableReturn
	activeTarget        config.ScopeRef
	activeRegionScope   *contexts.RegionRuntime
	activeGroupScopeID  config.GroupScopeID
	activeGroupMembers  []*contexts.RegionRuntime
	groupBrowse         groupBrowse
	store               *config.Store
	cfg                 config.Config
	typeCache           map[string][]list.Item
	browse              browse.Component         // the browse cluster (internal/app/browse): session caches + deps
	mutate              mutate.Component         // the mutate cluster (internal/app/mutate): write-flow state + deps
	contexts            contexts.Component       // the contexts cluster (internal/app/contexts): scope index/creds/runtime
	streams             streams.Component        // the streams cluster (internal/app/streams): event pane + trail limiter
	metrics             metrics.Component        // the metrics cluster (internal/app/metrics): CloudWatch metrics pane
	sessions            sessions.Component       // the sessions cluster (internal/app/sessions): SSM session modal + plugin handoff
	lambdaInvoke        invoke.Component         // the invoke cluster (internal/app/invoke): Lambda payload editor + confirm + result
	kinesisTable        svckinesiscomp.Component // the kinesis cluster (internal/app/svc/kinesis): shard table + tail
	kinesisProduce      kinesisProduce           // produce flow state (p from Kinesis stream pane)
	dynamoViewer        svcdynamo.Component      // the DynamoDB cluster (internal/app/svc/dynamodb): table viewer + item editor
	sqsPoll             sqs.Component            // the SQS cluster (internal/app/svc/sqs): poll form + results + produce + redrive
	sfn                 svcsfn.Component         // the sfn cluster (internal/app/svc/sfn): executions stream source + start-execution
	sfnStart            sfnStartFlow             // start-execution flow state (p from SFN executions pane)
	secretsReveal       svcsecrets.Component     // the Secrets Manager cluster (internal/app/svc/secrets): value reveal
	snsPublish          svcsns.Component         // the SNS cluster (internal/app/svc/sns): publish form + confirm + result
	ecsExec             svcecs.Component         // the ECS exec cluster (internal/app/svc/ecs): task/container picker + exec handoff
	eksHandoff          svceks.Component         // the EKS handoff cluster (internal/app/svc/eks): confirm + kubeconfig + k9s handoff
	s3                  svcs3.Component          // the svc/s3 cluster (internal/app/svc/s3): prefix-aware object browser + viewer
	s3Write             s3WriteFlow              // app-side state for the S3 editor/upload write flows (key prompt, picked path)
	filePicker          filePickerFlow           // shared produce-from-file picker (U) for SQS/Kinesis/DynamoDB (feature (e))
	typeStore           *typecache.Cache         // persistent (user cache dir) type-description cache; nil = disabled (tests)
	scopeStore          *scopecache.Cache        // persistent (user cache dir) types-per-(account,region) cache; nil = disabled (tests)
	fetch               *fetch.Fetcher
	gen                 int       // current browse generation, for stale-result rejection
	providers           providers // test seam for AWS loader construction; zero value = production wiring
	styles              Styles
	// readOnly gates the AWS-mutating entry points (create/edit/delete) behind
	// a status notice. Resolved at startup from --readonly / the readOnly:
	// config key (flag wins); never written back to cfg.
	readOnly bool
	// basePalette is the scope-independent resolved palette (defaults ← skin
	// ← inline theme); scopeAccent is the active target's accent override
	// ("" = none). refreshStyles derives m.styles from the pair and
	// propagates it to every live Styles copy (applyStyles).
	basePalette theme.Palette
	scopeAccent string

	help          help.Model
	status        string
	spinner       spinner.Model
	spinnerActive bool

	resourceType resourceTypeScreen
	groupedErrs  groupedErrorsScreen
	errorModal   errorModalScreen
	related      relatedScreen
	helpOverlay  helpScreen  // fullscreen help overlay behind overlayHelp
	peeks        []peekEntry // related-resource peek stack; top renders under overlayPeek
	peekSeq      int         // monotonically increasing peek token source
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

	basePalette := paletteForConfig(themesDirForStore(rt.Store), cfg)
	m := model{
		state:       screenResourceType,
		store:       rt.Store,
		cfg:         cfg,
		typeCache:   make(map[string][]list.Item),
		typeStore:   rt.TypeStore,
		scopeStore:  rt.ScopeStore,
		fetch:       rt.Fetcher,
		help:        help.New(),
		spinner:     sp,
		styles:      theme.FromPalette(basePalette),
		basePalette: basePalette,
		readOnly:    rt.ReadOnly,
	}
	m.help.Styles.ShortKey = m.styles.HotkeyLabel
	m.help.Styles.FullKey = m.styles.HotkeyLabel
	m.help.Styles.ShortDesc = m.styles.HotkeyDesc
	m.help.Styles.FullDesc = m.styles.HotkeyDesc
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
	m.contexts = contexts.New(contexts.Options{
		Keys:            appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles:          m.styles,
		ScopeCache:      m.scopeStore,
		ReservedAliases: builtinCommandAliases(),
	})
	m.streams = streams.New(streams.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	metricsCatalog, _ := metrics.Resolve(config.DefaultMetrics(), cfg.Metrics)
	m.metrics = metrics.New(metrics.Options{
		Keys:    appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles:  m.styles,
		Catalog: metricsCatalog,
	})
	m.sessions = sessions.New(sessions.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.lambdaInvoke = invoke.New(invoke.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.kinesisTable = svckinesiscomp.New(svckinesiscomp.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.dynamoViewer = svcdynamo.New(svcdynamo.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.sqsPoll = sqs.New(sqs.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.sfn = svcsfn.New(svcsfn.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.secretsReveal = svcsecrets.New(svcsecrets.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.snsPublish = svcsns.New(svcsns.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.ecsExec = svcecs.New(svcecs.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.eksHandoff = svceks.New(svceks.Options{
		Keys:   appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles: m.styles,
	})
	m.s3 = svcs3.New(svcs3.Options{
		Keys:         appkeys.Default().WithOverrides(cfg.Keybindings),
		Styles:       m.styles,
		MaxViewBytes: cfg.S3Config().MaxViewBytes,
	})
	m.contexts.Init(cfg, rt.Creds)
	m.resourceType = newResourceTypeScreen()
	m.groupedErrs = newGroupedErrorsScreen()
	m.errorModal = newErrorModalScreen()
	m.related = newRelatedScreen()
	m.helpOverlay = newHelpScreen()
	m.resourceType.showCommands(&m)
	if p, ok := rt.Dependencies.ModelProviders.(providers); ok {
		m.providers = p
		m.contexts.Session.Loaders = contexts.Loaders{Accounts: p.accounts, Regions: p.regions}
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
