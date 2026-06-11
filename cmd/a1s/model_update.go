package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/invoke"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/app/sessions"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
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
		// Badge: count new management events and raise the status badge.
		m.streams.HandleWatchEvents(msg)
		// Row-staleness marker: intersect event Resources[] against loaded rows
		// for the active type; mark hits with a dim "·" in the identifier cell.
		m.handleWatchEventsMarker(msg)
		return m, nil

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

	case mutate.CreateSchemaLoadedMsg:
		return m, m.mutate.HandleCreateSchemaLoaded(&m, msg)

	case mutate.EditReadyMsg:
		return m, m.mutate.HandleEditReady(&m, msg)

	case mutate.EditorClosedMsg:
		return m, m.mutate.HandleEditorClosed(&m, msg)

	case mutate.MutationStartedMsg:
		return m, m.mutate.HandleMutationStarted(&m, msg)

	case mutate.MutationStartErrMsg:
		return m, m.mutate.HandleMutationStartErr(&m, msg)

	case mutate.MutationDoneMsg:
		return m, m.mutate.HandleMutationDone(&m, msg)

	case mutate.DeleteBatchStartedMsg:
		return m, m.mutate.HandleDeleteBatchStarted(&m, msg)

	case mutate.DeleteBatchDoneMsg:
		return m, m.mutate.HandleDeleteBatchDone(&m, msg)

	case resumeSessionMsg:
		return m, m.handleResumeSession()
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
		m.help.ShowAll = !m.help.ShowAll
		m.propagateSize()
		return nil, true

	case resourceFilterKey(msg) && m.resourceFilterAvailable():
		return m.openResourceFilter(), true

	case key.Matches(msg, m.browse.Session.Keys.Filter) && m.commandPaletteAvailable():
		return m.openTypePalette(), true
	}

	return m.handleBrowserKeys(msg)
}

// handleBrowserKeys dispatches the browser-only navigation hotkeys (list and
// detail screens, no overlay open). Unhandled keys fall through to the
// screens so overloads like l (logs on log-capable types, column panning
// otherwise) keep working.
func (m *model) handleBrowserKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.overlay == overlayNone && (m.state == screenResourceList || m.state == screenResourceDetail) {
		switch {
		case key.Matches(msg, m.browse.Session.Keys.Columns):
			// Columns apply to the list; only open the picker from the list screen.
			if m.state == screenResourceList {
				return m.openColumnPicker(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Errors):
			if m.state == screenResourceList {
				return m.openGroupedErrors(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Prefetch):
			if m.state == screenResourceList {
				return m.beginPrefetchAll(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Create),
			key.Matches(msg, m.browse.Session.Keys.Edit),
			key.Matches(msg, m.browse.Session.Keys.Delete),
			key.Matches(msg, m.browse.Session.Keys.Tag),
			key.Matches(msg, m.browse.Session.Keys.Save):
			return m.handleMutationEntryKeys(msg)
		case relatedKey(msg):
			// Related references work from the list (selected row) AND the
			// detail view (the open resource). A no-op with no target. The
			// contexts table's 'o' (sso-role/new) is a different screen and
			// unreachable from this browser-only block.
			return m.openRelated(), true
		case key.Matches(msg, m.browse.Session.Keys.Logs):
			// Logs are gated to log-capable types; everywhere else the key
			// falls through so the list's h/l column panning keeps working.
			if m.logStreamAvailable() {
				return m.openLogStream(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.History):
			// CloudTrail history is available on any selected list row.
			if m.state == screenResourceList && m.browse.List.SelectedID() != "" {
				return m.openTrailStream(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Session):
			// SSM sessions are gated to AWS::EC2::Instance rows; elsewhere
			// the key falls through. Both session kinds (shell AND port
			// forward) sit behind the read-only gate: each hands the
			// operator a live channel into the instance.
			if m.sessionAvailable() {
				if m.readOnlyGate() {
					return nil, true
				}
				return m.openSessionModal(), true
			}
		case key.Matches(msg, m.browse.Session.Keys.Copy):
			// Copy the selected row's identifier to the system clipboard via
			// OSC 52. Works from the list (selected row) and the detail view
			// (open resource). A no-op when there is no identifier.
			return m.copyActiveIdentifier(), true
		case key.Matches(msg, m.browse.Session.Keys.Invoke):
			// Lambda invoke is gated to AWS::Lambda::Function rows; elsewhere
			// the key falls through. Invoke is behind the read-only gate:
			// it calls lambda:Invoke which runs the function (side effects).
			if m.invokeAvailable() {
				if m.readOnlyGate() {
					return nil, true
				}
				return m.openInvokeModal(), true
			}
		}
	}

	return nil, false
}

// handleMutationEntryKeys dispatches the write-surface entry hotkeys
// (create/edit/delete/save-export), each behind the read-only gate where it
// mutates AWS.
func (m *model) handleMutationEntryKeys(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.browse.Session.Keys.Create):
		// Create is list-only: it seeds a new resource of the current type.
		if m.state == screenResourceList {
			if m.readOnlyGate() {
				return nil, true
			}
			return m.mutate.OpenCreate(m), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Edit):
		// Edit works from the list (selected row) AND the detail view (the open
		// resource), like Delete. A no-op with no target (openEdit returns nil).
		if m.readOnlyGate() {
			return nil, true
		}
		return m.mutate.OpenEdit(m), true
	case key.Matches(msg, m.browse.Session.Keys.Delete):
		// Delete works from the list (selected row) AND the detail view (the open
		// resource). A no-op with no target (openDeleteOverlay returns nil).
		if m.readOnlyGate() {
			return nil, true
		}
		return m.openDeleteOverlay(), true
	case key.Matches(msg, m.browse.Session.Keys.Tag):
		// The bulk tag editor is list-only: it applies to marked rows (else
		// the selected row). A no-op with no target (OpenTagEditor returns nil).
		if m.state == screenResourceList {
			if m.readOnlyGate() {
				return nil, true
			}
			return m.mutate.OpenTagEditor(m), true
		}
	case key.Matches(msg, m.browse.Session.Keys.Save):
		if m.state == screenResourceList {
			return m.mutate.OpenSaveExport(m), true
		}
	}
	return nil, false
}

// readOnlyGate blocks an AWS-mutating entry point in read-only mode. The
// gate lives here at the entry-point dispatch level — never deeper in the
// mutate flows — so cancel paths, browsing, export, and prefetch (which
// don't mutate AWS) stay untouched.
func (m *model) readOnlyGate() bool {
	if !m.readOnly {
		return false
	}
	m.status = "⚠ read-only mode"
	return true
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
	}
	return false
}
