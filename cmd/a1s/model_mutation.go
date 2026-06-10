package main

import tea "charm.land/bubbletea/v2"
import "github.com/chucklehead-dev/a1s/internal/app/awserror"

func (m *model) handleMutationStarted(msg mutationStartedMsg) tea.Cmd {
	if !m.acceptMutationResult(msg.Op, msg.Gen, msg.ScopeKey, msg.TypeName, msg.SourcePath) {
		// Navigated away before the call returned: the create/edit temp file (if
		// any) is orphaned, so remove it.
		removeIfTemp(msg.SourcePath)
		return nil
	}
	if msg.Token == "" {
		// No request token to monitor: report submitted and refresh. For an update,
		// route through afterUpdate so detail refresh semantics match the monitored
		// success path.
		id := msg.Identifier
		if id == "" {
			id = msg.TypeName
		}
		m.status = msg.Op.Verb() + " submitted: " + id
		m.spinnerActive = false
		if msg.Op == mutationUpdate {
			ref := resourceRef{Scope: browseScopeFromCacheKey(msg.ScopeKey), Identifier: msg.Identifier}
			if m.editSess.path == msg.SourcePath {
				m.clearEditSession()
			} else {
				removeIfTemp(msg.SourcePath)
			}
			return m.afterUpdate(ref)
		}
		return m.reloadResourceList()
	}
	// Keep the create/edit session alive through the waiter so an async failure
	// can reopen the same document.
	waiter := m.mutationWaiter()
	if msg.Op == mutationCreate || msg.Op == mutationUpdate {
		var err error
		waiter, err = m.mutationWaiterForScope(browseScopeFromCacheKey(msg.ScopeKey))
		if err != nil {
			return func() tea.Msg {
				return mutationDoneMsg{
					Op:         msg.Op,
					Gen:        msg.Gen,
					ScopeKey:   msg.ScopeKey,
					TypeName:   msg.TypeName,
					Identifier: msg.Identifier,
					Err:        err,
					SourcePath: msg.SourcePath,
				}
			}
		}
	}
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick,
		awaitMutationCmd(waiter, msg.Op, msg.Gen, msg.TypeName, msg.ScopeKey, msg.Identifier, msg.Token, msg.SourcePath))
}

func (m *model) handleMutationStartErr(msg mutationStartErrMsg) tea.Cmd {
	if !m.acceptMutationResult(msg.Op, msg.Gen, msg.ScopeKey, msg.TypeName, msg.SourcePath) {
		removeIfTemp(msg.SourcePath)
		return nil
	}
	// A synchronous create/update rejection can be fixed by reopening the
	// document. (Deletes never reach here: they run through the delete-batch
	// machinery and fail via deleteBatchDoneMsg.)
	if msg.Op == mutationCreate && m.createSess.active && m.createSess.path == msg.SourcePath && msg.SourcePath != "" {
		return m.reopenCreateWithError("submit rejected: " + awserror.Format(msg.Err))
	}
	if msg.Op == mutationUpdate && m.editSess.active && m.editSess.path == msg.SourcePath && msg.SourcePath != "" {
		return m.reopenEditWithError("submit rejected: " + awserror.Format(msg.Err))
	}
	removeIfTemp(msg.SourcePath)
	m.showErrorModal(mutationErrorTitle(msg.Op, ""), msg.Err, m.resourceErrorFields(mutationErrorOperation(msg.Op), msg.TypeName, browseScopeFromCacheKey(msg.ScopeKey))...)
	return nil
}

func (m *model) handleMutationDone(msg mutationDoneMsg) tea.Cmd {
	if !m.acceptMutationResult(msg.Op, msg.Gen, msg.ScopeKey, msg.TypeName, msg.SourcePath) {
		removeIfTemp(msg.SourcePath)
		return nil
	}
	m.spinnerActive = false
	if msg.Err != nil {
		// Async failure. For a create/update whose session is still current, reopen
		// the editor with the error annotated so the user can fix and resubmit.
		if msg.Op == mutationCreate && m.createSess.active && m.createSess.path == msg.SourcePath && msg.SourcePath != "" {
			return m.reopenCreateWithError(awserror.Format(msg.Err))
		}
		if msg.Op == mutationUpdate && m.editSess.active && m.editSess.path == msg.SourcePath && msg.SourcePath != "" {
			return m.reopenEditWithError(awserror.Format(msg.Err))
		}
		removeIfTemp(msg.SourcePath)
		m.showErrorModal(mutationErrorTitle(msg.Op, msg.Identifier), msg.Err, m.resourceErrorFields(mutationErrorOperation(msg.Op), msg.TypeName, browseScopeFromCacheKey(msg.ScopeKey), errorModalField{Label: "identifier", Value: msg.Identifier})...)
		return nil
	}
	// Success: the create/edit temp file + session are done with.
	switch msg.Op {
	case mutationCreate:
		if m.createSess.path == msg.SourcePath {
			m.clearCreateSession()
		} else {
			removeIfTemp(msg.SourcePath)
		}
	case mutationUpdate:
		if m.editSess.path == msg.SourcePath {
			m.clearEditSession()
		} else {
			removeIfTemp(msg.SourcePath)
		}
	}
	id := msg.Identifier
	if id == "" {
		id = "resource"
	}
	m.status = msg.Op.Verb() + "d " + id // create->created, delete->deleted, update->updated
	if msg.Op == mutationUpdate {
		return m.afterUpdate(resourceRef{Scope: browseScopeFromCacheKey(msg.ScopeKey), Identifier: msg.Identifier})
	}
	return m.reloadResourceList()
}

// submitCreate issues the CreateResource for the validated desired-state. The
// session/temp file are retained until the async result lands (a synchronous
// rejection reopens the editor; success clears them).
func (m *model) submitCreate() tea.Cmd {
	if m.createSess.desired == "" {
		m.cancelCreate("create cancelled")
		return nil
	}
	typ, desired := m.createSess.typeName, m.createSess.desired
	scope := m.createSess.browseScope(m.browseScope())
	mut, err := m.mutatorForScope(scope)
	if err != nil {
		m.cancelCreate("")
		m.showErrorModal("Could not create resource", err,
			m.resourceErrorFields("CreateResource", typ, scope)...)
		return nil
	}
	m.overlay = overlayNone
	m.status = "creating " + typ + "…"
	m.spinnerActive = true
	m.propagateSize()
	return tea.Batch(m.spinner.Tick, createResourceCmd(mut, m.gen, typ, scope.CacheKey(), desired, m.createSess.path))
}

// submitUpdate issues UpdateResource for the validated patch. The session/temp
// file are retained until the async result lands (a synchronous or async
// rejection reopens the editor; success clears them).
func (m *model) submitUpdate() tea.Cmd {
	if m.editSess.patch == "" {
		m.cancelEdit("edit cancelled")
		return nil
	}
	typ, id, patch := m.editSess.typeName, m.editSess.identifier, m.editSess.patch
	ref := m.editSess.resourceRef(m.browseScope())
	mut, err := m.mutatorForScope(ref.Scope)
	if err != nil {
		m.cancelEdit("")
		m.showErrorModal("Could not update resource", err,
			m.resourceErrorFields("UpdateResource", typ, ref.Scope, errorModalField{Label: "identifier", Value: id})...)
		return nil
	}
	m.overlay = overlayNone
	m.status = "updating " + id + "…"
	m.spinnerActive = true
	m.propagateSize()
	return tea.Batch(m.spinner.Tick, updateResourceCmd(mut, m.gen, typ, ref.Scope.CacheKey(), id, patch, m.editSess.path))
}

// afterUpdate refreshes the UI after a successful update: it invalidates the
// resource's cached detail, then refreshes the open detail view in place when
// we're on it, else re-pages the whole list.
func (m *model) afterUpdate(ref resourceRef) tea.Cmd {
	ref = ref.WithScopeFallback(m.browseScope())
	if m.fetch != nil && ref.Identifier != "" {
		m.fetch.Invalidate(ref.Scope.CacheKey(), m.aws.typeName, ref.Identifier)
	}
	if m.state == screenResourceDetail && m.browse.Detail.Ref(m.browseScope()).Matches(ref) {
		return m.refreshDetail()
	}
	return m.reloadResourceList()
}

func (m *model) acceptMutationResult(op mutationOp, gen int, scopeKey, typeName, sourcePath string) bool {
	if m.aws == nil || gen != m.gen || typeName != m.aws.typeName {
		return false
	}
	if op == mutationCreate {
		if m.createSess.active {
			if m.createSess.path != sourcePath {
				return false
			}
			return scopeKey == m.createSess.browseScope(m.browseScope()).CacheKey()
		}
		return scopeKey == m.browseScopeKey()
	}
	if op != mutationUpdate {
		return scopeKey == m.browseScopeKey()
	}
	if !m.editSess.active {
		return false
	}
	if m.editSess.path != sourcePath {
		return false
	}
	return scopeKey == m.editSess.resourceRef(m.browseScope()).Scope.CacheKey()
}

func mutationErrorTitle(op mutationOp, identifier string) string {
	title := "Create failed"
	if op == mutationUpdate {
		title = "Update failed"
	}
	if identifier != "" {
		title += ": " + identifier
	}
	return title
}

func mutationErrorOperation(op mutationOp) string {
	if op == mutationUpdate {
		return "UpdateResource"
	}
	return "CreateResource"
}
