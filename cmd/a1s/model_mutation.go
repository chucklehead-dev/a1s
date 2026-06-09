package main

import tea "charm.land/bubbletea/v2"

func (m *model) handleMutationStarted(msg mutationStartedMsg) tea.Cmd {
	if !m.acceptMutationResult(msg.op, msg.gen, msg.scopeKey, msg.typeName, msg.sourcePath) {
		// Navigated away before the call returned: the create/edit temp file (if
		// any) is orphaned, so remove it.
		removeIfTemp(msg.sourcePath)
		return nil
	}
	if msg.token == "" {
		// No request token to monitor: report submitted and refresh. For an update,
		// route through afterUpdate so detail refresh semantics match the monitored
		// success path.
		id := msg.identifier
		if id == "" {
			id = msg.typeName
		}
		m.status = msg.op.verb() + " submitted: " + id
		m.spinnerActive = false
		if msg.op == mutationUpdate {
			ref := resourceRef{scope: browseScopeFromCacheKey(msg.scopeKey), identifier: msg.identifier}
			if m.editSess.path == msg.sourcePath {
				m.clearEditSession()
			} else {
				removeIfTemp(msg.sourcePath)
			}
			return m.afterUpdate(ref)
		}
		return m.reloadResourceList()
	}
	// Keep the create/edit session alive through the waiter so an async failure
	// can reopen the same document.
	waiter := m.mutationWaiter()
	if msg.op == mutationCreate || msg.op == mutationUpdate {
		var err error
		waiter, err = m.mutationWaiterForScope(browseScopeFromCacheKey(msg.scopeKey))
		if err != nil {
			return func() tea.Msg {
				return mutationDoneMsg{
					op:         msg.op,
					gen:        msg.gen,
					scopeKey:   msg.scopeKey,
					typeName:   msg.typeName,
					identifier: msg.identifier,
					err:        err,
					sourcePath: msg.sourcePath,
				}
			}
		}
	}
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick,
		awaitMutationCmd(waiter, msg.op, msg.gen, msg.typeName, msg.scopeKey, msg.identifier, msg.token, msg.sourcePath))
}

func (m *model) handleMutationStartErr(msg mutationStartErrMsg) tea.Cmd {
	if !m.acceptMutationResult(msg.op, msg.gen, msg.scopeKey, msg.typeName, msg.sourcePath) {
		removeIfTemp(msg.sourcePath)
		return nil
	}
	// A synchronous create/update rejection can be fixed by reopening the document.
	// Delete just surfaces the error.
	if msg.op == mutationCreate && m.createSess.active && m.createSess.path == msg.sourcePath && msg.sourcePath != "" {
		return m.reopenCreateWithError("submit rejected: " + formatAWSError(msg.err))
	}
	if msg.op == mutationUpdate && m.editSess.active && m.editSess.path == msg.sourcePath && msg.sourcePath != "" {
		return m.reopenEditWithError("submit rejected: " + formatAWSError(msg.err))
	}
	removeIfTemp(msg.sourcePath)
	m.showErrorModal(mutationErrorTitle(msg.op, ""), msg.err, m.resourceErrorFields(mutationErrorOperation(msg.op), msg.typeName, browseScopeFromCacheKey(msg.scopeKey))...)
	return nil
}

func (m *model) handleMutationDone(msg mutationDoneMsg) tea.Cmd {
	if !m.acceptMutationResult(msg.op, msg.gen, msg.scopeKey, msg.typeName, msg.sourcePath) {
		removeIfTemp(msg.sourcePath)
		return nil
	}
	m.spinnerActive = false
	if msg.err != nil {
		// Async failure. For a create/update whose session is still current, reopen
		// the editor with the error annotated so the user can fix and resubmit.
		if msg.op == mutationCreate && m.createSess.active && m.createSess.path == msg.sourcePath && msg.sourcePath != "" {
			return m.reopenCreateWithError(formatAWSError(msg.err))
		}
		if msg.op == mutationUpdate && m.editSess.active && m.editSess.path == msg.sourcePath && msg.sourcePath != "" {
			return m.reopenEditWithError(formatAWSError(msg.err))
		}
		removeIfTemp(msg.sourcePath)
		m.showErrorModal(mutationErrorTitle(msg.op, msg.identifier), msg.err, m.resourceErrorFields(mutationErrorOperation(msg.op), msg.typeName, browseScopeFromCacheKey(msg.scopeKey), errorModalField{Label: "identifier", Value: msg.identifier})...)
		return nil
	}
	// Success: the create/edit temp file + session are done with.
	switch msg.op {
	case mutationCreate:
		if m.createSess.path == msg.sourcePath {
			m.clearCreateSession()
		} else {
			removeIfTemp(msg.sourcePath)
		}
	case mutationUpdate:
		if m.editSess.path == msg.sourcePath {
			m.clearEditSession()
		} else {
			removeIfTemp(msg.sourcePath)
		}
	}
	id := msg.identifier
	if id == "" {
		id = "resource"
	}
	m.status = msg.op.verb() + "d " + id // create->created, delete->deleted, update->updated
	if msg.op == mutationUpdate {
		return m.afterUpdate(resourceRef{scope: browseScopeFromCacheKey(msg.scopeKey), identifier: msg.identifier})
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
	return tea.Batch(m.spinner.Tick, createResourceCmd(mut, m.gen, typ, scope.cacheKey(), desired, m.createSess.path))
}

// submitDelete issues DeleteResource for the confirmed target. When invoked from
// the detail view it first steps back to the list, so the post-delete refresh is
// visible and the user isn't left on a doomed detail screen.
func (m *model) submitDelete() tea.Cmd {
	if len(m.deleteBatch.Targets) > 0 && m.deleteBatch.Status == deleteBatchConfirming {
		return m.submitDeleteBatch()
	}
	typ, id := m.confirm.typeName, m.confirm.identifier
	m.closeOverlay()
	var nav tea.Cmd
	if m.state == screenResourceDetail {
		nav = m.goBack() // detail -> list (does not bump gen, so the result still matches)
	}
	m.status = "deleting " + id + "…"
	m.spinnerActive = true
	return tea.Batch(nav, m.spinner.Tick, deleteResourceCmd(m.mutator(), m.gen, typ, m.browseScopeKey(), id))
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
	mut, err := m.mutatorForScope(ref.scope)
	if err != nil {
		m.cancelEdit("")
		m.showErrorModal("Could not update resource", err,
			m.resourceErrorFields("UpdateResource", typ, ref.scope, errorModalField{Label: "identifier", Value: id})...)
		return nil
	}
	m.overlay = overlayNone
	m.status = "updating " + id + "…"
	m.spinnerActive = true
	m.propagateSize()
	return tea.Batch(m.spinner.Tick, updateResourceCmd(mut, m.gen, typ, ref.scope.cacheKey(), id, patch, m.editSess.path))
}

// afterUpdate refreshes the UI after a successful update: it invalidates the
// resource's cached detail, then refreshes the open detail view in place when
// we're on it, else re-pages the whole list.
func (m *model) afterUpdate(ref resourceRef) tea.Cmd {
	ref = ref.withScopeFallback(m.browseScope())
	if m.fetch != nil && ref.identifier != "" {
		m.fetch.Invalidate(ref.scope.cacheKey(), m.aws.typeName, ref.identifier)
	}
	if m.state == screenResourceDetail && m.resourceDtl.ref(m).matches(ref) {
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
			return scopeKey == m.createSess.browseScope(m.browseScope()).cacheKey()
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
	return scopeKey == m.editSess.resourceRef(m.browseScope()).scope.cacheKey()
}

func mutationErrorTitle(op mutationOp, identifier string) string {
	title := "Create failed"
	switch op {
	case mutationDelete:
		title = "Delete failed"
	case mutationUpdate:
		title = "Update failed"
	}
	if identifier != "" {
		title += ": " + identifier
	}
	return title
}

func mutationErrorOperation(op mutationOp) string {
	switch op {
	case mutationDelete:
		return "DeleteResource"
	case mutationUpdate:
		return "UpdateResource"
	default:
		return "CreateResource"
	}
}
