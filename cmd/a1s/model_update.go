package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/invoke"
	"github.com/chucklehead-dev/a1s/internal/app/metrics"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	svcdynamo "github.com/chucklehead-dev/a1s/internal/app/svc/dynamodb"
	svcecs "github.com/chucklehead-dev/a1s/internal/app/svc/ecs"
	svceks "github.com/chucklehead-dev/a1s/internal/app/svc/eks"
	"github.com/chucklehead-dev/a1s/internal/app/svc/secrets"
	svcsns "github.com/chucklehead-dev/a1s/internal/app/svc/sns"
	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
	"log"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Tee every message to the debug log when A1S_DEBUG is set (see main.go). This
	// is the only place to watch the async message flow; it never touches View, so
	// it cannot perturb the pure-state render tests.
	if debug {
		log.Printf("%T %+v", msg, msg)
	}
	// Sweep in-flight SSO token refreshes to disk. The lazy refresh_token
	// grant runs inside the SDK credentials cache on whatever goroutine needed
	// role creds and cannot persist from there; sweeping on every message
	// means the result message of the command that triggered the refresh
	// lands the rotated token in credentials.yaml. No-drift sweeps are a few
	// mutex-guarded field compares.
	m.contexts.PersistRefreshedSSOTokens(&m)
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m, m.handleWindowSize(msg)

	case tea.KeyPressMsg:
		if cmd, handled := m.handleGlobalKeys(msg); handled {
			return m, cmd
		}

	case spinner.TickMsg:
		return m, m.handleSpinnerTick(msg)

	case errMsg:
		m.handleErrMsg(msg)
		return m, nil

	case contexts.ErrMsg:
		m.showErrorModal("Operation failed", msg.Err)
		return m, nil

	case contexts.SSOAccountRolesStreamMsg:
		return m, m.handleSsoAccountRolesStream(msg)

	case browse.PageMsg:
		return m, m.handleResourcesPage(msg)

	case browse.PageErrMsg:
		m.handleResourcesPageErr(msg)
		return m, nil

	case browse.DetailReadyMsg:
		return m, m.handleResourceDetailReady(msg)

	case peekDetailReadyMsg:
		m.handlePeekDetailReady(msg)
		return m, nil

	case relatedScanPageMsg:
		// One landed page of a secondary-key list-scan; generation-guarded,
		// stale pages are dropped inside the handler.
		return m, m.handleRelatedScanPage(msg)

	case browse.FilterDebouncedMsg:
		return m, m.handleResourceFilterDebounced(msg)

	case streams.EventsMsg:
		// Handled at the top level like other async results; the pane's own
		// generation (bumped on open/refresh/close) is the stale-guard.
		return m, m.streams.HandleEvents(&m, msg)

	case streams.FollowTickMsg:
		return m, m.streams.HandleFollowTick(msg)

	case streams.TailStartedMsg:
		return m, m.streams.HandleTailStarted(&m, msg)

	case streams.TailEventsMsg:
		return m, m.streams.HandleTailEvents(&m, msg)

	case streams.WatchTickMsg:
		return m, m.streams.HandleWatchTick(msg)

	case streams.WatchEventsMsg:
		return m, m.handleWatchEvents(msg)

	case streams.WatchAlarmsMsg:
		// The ALARM-count badge's poll result; stale-guarded inside the
		// component by the watch generation, like WatchEventsMsg.
		m.streams.HandleWatchAlarms(msg)
		return m, nil

	case metrics.SeriesMsg:
		// Handled at the top level like other async results; the pane's own
		// generation (bumped on open/refresh/range-change/close) is the
		// stale-guard.
		return m, m.metrics.HandleSeries(&m, msg)

	case sessions.VerifiedMsg:
		// Handled at the top level like other async results; the modal's own
		// generation (bumped on open/close) is the stale-guard.
		return m, m.sessions.HandleVerified(&m, msg)

	case sessions.StartedMsg:
		return m, m.sessions.HandleStarted(&m, msg)

	case sessions.PluginExitedMsg:
		// Matched by the live handoff's session id, not generation: the
		// modal closes before the terminal handoff (see sessions/messages.go).
		return m, m.sessions.HandlePluginExited(&m, msg)

	case invoke.EditorClosedMsg:
		// Only handled when the invoke overlay owns a temp file; stale
		// closes (path mismatch) are dropped inside the cluster.
		return m, m.lambdaInvoke.HandleEditorClosed(&m, msg)

	case invoke.InvokeResultMsg:
		// Generation-guarded; stale results are dropped inside the cluster.
		return m, m.lambdaInvoke.HandleInvokeResult(&m, msg)

	case invoke.LogsFromInvokeMsg:
		// 'l' from the result view: jump to CloudWatch logs for the function
		// WITH follow on. The invoke overlay is closed inside openLogStreamFromInvoke.
		return m, m.openLogStreamFromInvoke(msg.FunctionName)

	case resumeSessionMsg:
		return m, m.handleResumeSession()
	}

	if cmd, handled := m.handleS3Messages(msg); handled {
		return m, cmd
	}

	if cmd, handled := m.handleMutateMessages(msg); handled {
		return m, cmd
	}
	if cmd, handled := m.handleServiceMessages(msg); handled {
		return m, cmd
	}

	// Route to the active overlay if one is open, else the active screen.
	var cmd tea.Cmd
	if m.overlay != overlayNone {
		cmd = m.updateOverlay(msg)
	} else {
		cmd = m.updateScreen(msg)
	}
	return m, cmd
}

// handleMutateMessages routes the mutate cluster's async result messages
// (create/edit schema + editor round-trip, mutation lifecycle, delete batch),
// split out of Update so the root dispatch stays within its length budget.
// Each handler is the mutate component's; the model only relays.
func (m *model) handleMutateMessages(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case mutate.CreateSchemaLoadedMsg:
		return m.mutate.HandleCreateSchemaLoaded(m, msg), true
	case mutate.EditReadyMsg:
		return m.mutate.HandleEditReady(m, msg), true
	case mutate.EditorClosedMsg:
		return m.mutate.HandleEditorClosed(m, msg), true
	case mutate.MutationStartedMsg:
		return m.mutate.HandleMutationStarted(m, msg), true
	case mutate.MutationStartErrMsg:
		return m.mutate.HandleMutationStartErr(m, msg), true
	case mutate.MutationDoneMsg:
		return m.mutate.HandleMutationDone(m, msg), true
	case mutate.DeleteBatchStartedMsg:
		return m.mutate.HandleDeleteBatchStarted(m, msg), true
	case mutate.DeleteBatchDoneMsg:
		return m.mutate.HandleDeleteBatchDone(m, msg), true
	}
	return nil, false
}

// handleServiceMessages routes the service-wave cluster async results (Kinesis
// produce, SQS poll/produce/redrive, DynamoDB query/scan/write), split out of
// Update so the root dispatch stays within its length budget. Mirrors
// handleMutateMessages: each handler is the cluster's; the model only relays.
func (m *model) handleServiceMessages(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case kinesisProduceEditorClosedMsg:
		return m.handleKinesisProduceEditorClosed(msg), true
	case kinesisProduceResultMsg:
		return m.handleKinesisProduceResult(msg), true
	case sqs.AttrsFetchedMsg:
		return m.sqsPoll.HandleAttrsFetched(m, msg), true
	case sqs.PollResultMsg:
		return m.sqsPoll.HandlePollResult(m, msg), true
	case sqs.ConsumeResultMsg:
		return m.sqsPoll.HandleConsumeResult(m, msg), true
	case sqs.SendResultMsg:
		return m.sqsPoll.HandleSendResult(m, msg), true
	case sqs.RedriveResultMsg:
		return m.sqsPoll.HandleRedriveResult(m, msg), true
	case sqs.EditorClosedMsg:
		return m.sqsPoll.HandleEditorClosed(m, msg), true
	case svcdynamo.SchemaReadyMsg:
		return m.dynamoViewer.HandleSchemaReady(m, msg), true
	case svcdynamo.QueryPageMsg:
		return m.dynamoViewer.HandleQueryPage(m, msg), true
	case svcdynamo.ScanPageMsg:
		return m.dynamoViewer.HandleScanPage(m, msg), true
	case svcdynamo.PutItemResultMsg:
		return m.dynamoViewer.HandlePutItemResult(m, msg), true
	case svcdynamo.EditorClosedMsg:
		return m.dynamoViewer.HandleEditorClosed(m, msg), true
	// --- Step Functions (service wave extra) ---
	case sfnStartEditorClosedMsg:
		return m.handleSFNStartEditorClosed(msg), true
	case sfnStartResultMsg:
		return m.handleSFNStartResult(msg), true
		// --- end Step Functions ---
	// --- Secrets Manager (service wave: value viewer) ---
	case secrets.RevealResultMsg:
		return m.secretsReveal.HandleRevealResult(m, msg), true
	// --- SNS (service wave: extras) ---
	case svcsns.AttrsFetchedMsg:
		return m.snsPublish.HandleAttrsFetched(m, msg), true
	case svcsns.PublishResultMsg:
		return m.snsPublish.HandlePublishResult(m, msg), true
	case svcsns.EditorClosedMsg:
		return m.snsPublish.HandleEditorClosed(m, msg), true
		// --- end SNS ---
	// --- ECS exec ---
	case svcecs.TasksResolvedMsg:
		return m.ecsExec.HandleTasksResolved(m, msg), true
	case svcecs.ExecStartedMsg:
		return m.ecsExec.HandleExecStarted(m, msg), true
	case svcecs.PluginExitedMsg:
		// Matched by the live handoff's session id (the modal closes before
		// the terminal handoff, exactly as sessions.PluginExitedMsg documents).
		return m.ecsExec.HandlePluginExited(m, msg), true
		// --- end ECS exec ---
	// --- EKS handoff (service wave slice 6) ---
	case svceks.ClusterDescribedMsg:
		return m.eksHandoff.HandleClusterDescribed(m, msg), true
	case svceks.K9sExitedMsg:
		// Matched by the live handoff's kubeconfig path (the modal closes
		// before the terminal handoff); the handler deletes the temp file.
		return m.eksHandoff.HandleK9sExited(m, msg), true
		// --- end EKS handoff ---
	}
	return nil, false
}

func (m *model) handleWindowSize(msg tea.WindowSizeMsg) tea.Cmd {
	m.width, m.height = msg.Width, msg.Height
	m.help.SetWidth(msg.Width)
	m.propagateSize()
	return nil
}

func (m *model) handleSpinnerTick(msg spinner.TickMsg) tea.Cmd {
	if m.spinnerActive {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return cmd
	}
	return nil
}

func (m *model) handleErrMsg(msg errMsg) {
	m.showErrorModal("Operation failed", msg.err)
}

func (m *model) handleSsoAccountRolesStream(msg contexts.SSOAccountRolesStreamMsg) tea.Cmd {
	if m.state == screenContextTable && m.contexts.InSSORolesMode() {
		return m.contexts.HandleSSOAccountRolesStream(m, msg)
	}
	if !msg.Event.Done && msg.Event.Err == nil {
		return contexts.WaitForSsoAccountRolesStream(msg.Events)
	}
	return nil
}

func (m *model) handleResourcesPage(msg browse.PageMsg) tea.Cmd {
	// List data is handled at the top level so an in-flight page that lands while
	// a picker overlay is open is still applied. The app owns the stale-guard and
	// the group fan-out bookkeeping (PageFlow); the screen owns row building.
	if msg.Stamp.StaleFor(m.browseSnapshot()) {
		return nil
	}
	flow := browse.PageFlow{}
	if m.activeGroupScopeID != "" {
		m.noteGroupPageDone()
		flow = browse.PageFlow{
			Group:   true,
			Loading: func() bool { return m.groupBrowse.pageLoads > 0 },
			Continue: func(rowScope browse.Scope, nextToken *string) tea.Cmd {
				return m.loadNextGroupResourcePage(rowScope, nextToken)
			},
		}
	}
	return m.browse.ApplyPage(m, msg, flow)
}

func (m *model) handleResourcesPageErr(msg browse.PageErrMsg) {
	// Clear the list loading flag only for the current generation's page load.
	if msg.Stamp.StaleFor(m.browseSnapshot()) {
		return
	}
	if m.activeGroupScopeID != "" {
		m.recordGroupListingError(msg)
		m.noteGroupPageDone()
		m.browse.List.Loading = m.groupBrowse.pageLoads > 0
		return
	}
	m.browse.List.Err = ""
	m.spinnerActive = false
	m.browse.List.Loading = false
	m.showErrorModal("Could not load resources", msg.Err, m.resourceErrorFields("ListResources", msg.Stamp.TypeName, msg.Stamp.TargetScope(m.browseSnapshot()))...)
}

func (m *model) handleResourceDetailReady(msg browse.DetailReadyMsg) tea.Cmd {
	// Always re-arm the waiter so streamed results never back up.
	wait := browse.WaitForDetail(m.fetch.Results())
	// Drop stale results (superseded generation or a different type). The stamp
	// carries no target scope — details patch by row ref below.
	if msg.Stamp.StaleFor(m.browseSnapshot()) {
		return wait
	}
	ref := msg.Ref(m.browseScope())
	detailOpen := m.state == screenResourceDetail && m.browse.Detail.Ref(m.browseScope()).Matches(ref)
	renderDetail := detailOpen && !m.browse.Detail.Loaded()
	if msg.Err == nil {
		if m.fetch != nil {
			typeName := msg.Stamp.TypeName
			if typeName == "" && m.aws != nil {
				typeName = m.aws.typeName
			}
			if typeName != "" {
				m.fetch.Store(ref.Scope.CacheKey(), typeName, msg.Identifier, msg.JSON)
			}
		}
		m.browse.List.PatchDetailRef(m, ref)
		// Detail opened before its fetch landed (cache miss / single-resource
		// refresh): render it from the freshly-cached JSON.
		if renderDetail {
			m.browse.Detail.ShowJSONRef(ref, msg.JSON)
		}
		// The related-references overlay opened before its priority fetch
		// landed: extract rows from the freshly-cached JSON.
		if m.overlay == overlayRelated && m.related.matchesDetail(ref, msg.Stamp.TypeName) {
			m.related.populate(m, msg.JSON)
		}
	} else if m.overlay == overlayRelated && m.related.matchesDetail(ref, msg.Stamp.TypeName) {
		m.related.fail(msg.Err)
	} else if renderDetail {
		// Surface the error only for the fetch the open detail view is waiting on.
		m.browse.Detail.ShowErrorRef(ref, msg.Err)
		m.showErrorModal("Could not load resource detail", msg.Err, m.resourceErrorFields("GetResource", msg.Stamp.TypeName, ref.Scope, errorModalField{Label: "identifier", Value: ref.Identifier})...)
	}
	m.mutate.HandleExportDetailReady(m, msg, ref)
	m.spinnerActive = m.mutate.ExportJobActive() || !m.fetch.Idle()
	return wait
}

func (m *model) handleResumeSession() tea.Cmd {
	if cmd, ok := m.resumeActiveScope(); ok {
		return cmd
	}
	if len(m.cfg.Credentials) == 0 && len(m.cfg.RegionScopes) == 0 && len(m.cfg.GroupScopes) == 0 {
		return m.openContextTable(contexts.TableCredentials)
	}
	return m.openContextTable(contexts.TableResources)
}

func (m *model) updateScreen(msg tea.Msg) tea.Cmd {
	if e, ok := screenRegistry[m.state]; ok {
		return e.get(m).update(m, msg)
	}
	return nil
}

func (m *model) updateOverlay(msg tea.Msg) tea.Cmd {
	if e, ok := overlayRegistry[m.overlay]; ok {
		return e.get(m).update(m, msg)
	}
	return nil
}

// handleGlobalKeys processes app-wide bindings. It returns handled=true when it
// fully consumes the key. Single-character bindings are suppressed while a
// text-entry/filter is focused so typed characters reach the input.
func (m *model) handleGlobalKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	// ctrl+c always quits, regardless of focus.
	if msg.String() == "ctrl+c" {
		return tea.Quit, true
	}

	if m.textEntryFocused() {
		return nil, false
	}

	switch {
	case key.Matches(msg, m.browse.Session.Keys.Help):
		return m.openHelp(), true

	case resourceFilterKey(msg) && m.resourceFilterAvailable():
		return m.openResourceFilter(), true

	case key.Matches(msg, m.browse.Session.Keys.Filter) && m.commandPaletteAvailable():
		return m.openTypePalette(), true
	}

	// S3 browser object-row ACTIONS (open/props/presign/new/upload/export/delete)
	// dispatch before the browser screen sees the key, so an action key never
	// reaches the object table. Navigation/enter/esc/filter/marks fall through.
	if cmd, handled := m.handleS3BrowserKeys(msg); handled {
		return cmd, true
	}

	return m.handleBrowserKeys(msg)
}

func (m *model) commandPaletteAvailable() bool {
	if m.overlay != overlayNone {
		return false
	}
	switch m.state {
	case screenResourceList, screenResourceDetail:
		return true
	case screenContextTable:
		return m.contexts.Table.Mode == contexts.TableModeTable
	default:
		return false
	}
}

func (m *model) resourceFilterAvailable() bool {
	return m.overlay == overlayNone && m.state == screenResourceList
}

func resourceFilterKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return key.Mod == 0 && (key.Code == '/' || msg.String() == "/")
}

// textEntryFocused reports whether the active view has a focused text input or
// an actively-editing list filter, in which case global single-char keys must
// pass through.
func (m *model) textEntryFocused() bool {
	// The Kinesis produce flow's partition-key prompt captures text entry even
	// while the stream pane overlay is active (no dedicated overlay for produce).
	if m.kinesisProduceFocused() {
		return true
	}
	if m.overlay != overlayNone {
		if e, ok := overlayRegistry[m.overlay]; ok && e.filterActive != nil {
			return e.filterActive(m)
		}
		return false
	}
	switch m.state {
	case screenResourceType:
		return m.resourceType.prompt.Focused()
	case screenResourceDetail:
		// The detail view's inline search input: typed characters belong to the
		// query, not to single-char hotkeys like 'e'.
		return m.browse.Detail.SearchFocused()
	case screenContextTable:
		return m.contexts.TableTextEntryFocused()
	case screenS3Browser:
		// The S3 browser's `/` filter or an open key/path write prompt: typed
		// characters belong to the input, not to single-char hotkeys.
		return m.s3.TextEntryFocused()
	}
	return false
}
