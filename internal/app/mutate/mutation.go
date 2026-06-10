package mutate

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/browse"
)

func (c *Component) HandleMutationStarted(h Host, msg MutationStartedMsg) tea.Cmd {
	if !c.acceptMutationResult(h, msg.Op, msg.Gen, msg.ScopeKey, msg.TypeName, msg.SourcePath) {
		// Navigated away before the call returned: the create/edit temp file
		// (if any) is orphaned, so remove it.
		RemoveIfTemp(msg.SourcePath)
		return nil
	}
	if msg.Token == "" {
		// No request token to monitor: report submitted and refresh. For an
		// update, route through afterUpdate so detail refresh semantics match
		// the monitored success path.
		id := msg.Identifier
		if id == "" {
			id = msg.TypeName
		}
		h.SetStatus(msg.Op.Verb() + " submitted: " + id)
		h.SetBusy(false)
		if msg.Op == MutationUpdate {
			ref := browse.Ref{Scope: browse.ScopeFromCacheKey(msg.ScopeKey), Identifier: msg.Identifier}
			if c.EditSess.Path == msg.SourcePath {
				c.ClearEditSession()
			} else {
				RemoveIfTemp(msg.SourcePath)
			}
			return c.afterUpdate(h, ref)
		}
		return h.Reload()
	}
	// Keep the create/edit session alive through the waiter so an async
	// failure can reopen the same document. The op here is always
	// create|update (deletes run on the batch machinery), so the waiter
	// always resolves per-scope.
	waiter, err := h.MutationWaiter(browse.ScopeFromCacheKey(msg.ScopeKey))
	if err != nil {
		return func() tea.Msg {
			return MutationDoneMsg{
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
	return tea.Batch(h.SetBusy(true),
		AwaitMutationCmd(waiter, msg.Op, msg.Gen, msg.TypeName, msg.ScopeKey, msg.Identifier, msg.Token, msg.SourcePath))
}

func (c *Component) HandleMutationStartErr(h Host, msg MutationStartErrMsg) tea.Cmd {
	if !c.acceptMutationResult(h, msg.Op, msg.Gen, msg.ScopeKey, msg.TypeName, msg.SourcePath) {
		RemoveIfTemp(msg.SourcePath)
		return nil
	}
	// A synchronous create/update rejection can be fixed by reopening the
	// document. (Deletes never reach here: they run through the delete-batch
	// machinery and fail via DeleteBatchDoneMsg.)
	if msg.Op == MutationCreate && c.CreateSess.Active && c.CreateSess.Path == msg.SourcePath && msg.SourcePath != "" {
		return c.ReopenCreateWithError(h, "submit rejected: "+awserror.Format(msg.Err))
	}
	if msg.Op == MutationUpdate && c.EditSess.Active && c.EditSess.Path == msg.SourcePath && msg.SourcePath != "" {
		return c.ReopenEditWithError(h, "submit rejected: "+awserror.Format(msg.Err))
	}
	RemoveIfTemp(msg.SourcePath)
	h.ShowError(mutationErrorTitle(msg.Op, ""), mutationErrorOperation(msg.Op), msg.TypeName, browse.ScopeFromCacheKey(msg.ScopeKey), msg.Err)
	return nil
}

func (c *Component) HandleMutationDone(h Host, msg MutationDoneMsg) tea.Cmd {
	if !c.acceptMutationResult(h, msg.Op, msg.Gen, msg.ScopeKey, msg.TypeName, msg.SourcePath) {
		RemoveIfTemp(msg.SourcePath)
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		// Async failure. For a create/update whose session is still current,
		// reopen the editor with the error annotated so the user can fix and
		// resubmit.
		if msg.Op == MutationCreate && c.CreateSess.Active && c.CreateSess.Path == msg.SourcePath && msg.SourcePath != "" {
			return c.ReopenCreateWithError(h, awserror.Format(msg.Err))
		}
		if msg.Op == MutationUpdate && c.EditSess.Active && c.EditSess.Path == msg.SourcePath && msg.SourcePath != "" {
			return c.ReopenEditWithError(h, awserror.Format(msg.Err))
		}
		RemoveIfTemp(msg.SourcePath)
		h.ShowError(mutationErrorTitle(msg.Op, msg.Identifier), mutationErrorOperation(msg.Op), msg.TypeName, browse.ScopeFromCacheKey(msg.ScopeKey), msg.Err,
			ErrorField{Label: "identifier", Value: msg.Identifier})
		return nil
	}
	// Success: the create/edit temp file + session are done with.
	switch msg.Op {
	case MutationCreate:
		if c.CreateSess.Path == msg.SourcePath {
			c.ClearCreateSession()
		} else {
			RemoveIfTemp(msg.SourcePath)
		}
	case MutationUpdate:
		if c.EditSess.Path == msg.SourcePath {
			c.ClearEditSession()
		} else {
			RemoveIfTemp(msg.SourcePath)
		}
	}
	id := msg.Identifier
	if id == "" {
		id = "resource"
	}
	h.SetStatus(msg.Op.Verb() + "d " + id) // create->created, delete->deleted, update->updated
	if msg.Op == MutationUpdate {
		return c.afterUpdate(h, browse.Ref{Scope: browse.ScopeFromCacheKey(msg.ScopeKey), Identifier: msg.Identifier})
	}
	return h.Reload()
}

// SubmitCreate issues the CreateResource for the validated desired-state. The
// session/temp file are retained until the async result lands (a synchronous
// rejection reopens the editor; success clears them).
func (c *Component) SubmitCreate(h Host) tea.Cmd {
	if c.CreateSess.Desired == "" {
		c.CancelCreate(h, "create cancelled")
		return nil
	}
	snap := h.Snapshot()
	typ, desired := c.CreateSess.TypeName, c.CreateSess.Desired
	scope := c.CreateSess.Scope(snap.Scope)
	mut, err := h.Mutator(scope)
	if err != nil {
		c.CancelCreate(h, "")
		h.ShowError("Could not create resource", "CreateResource", typ, scope, err)
		return nil
	}
	h.OpenOverlay(OverlayNone)
	h.SetStatus("creating " + typ + "…")
	return tea.Batch(h.SetBusy(true), CreateResourceCmd(mut, snap.Gen, typ, scope.CacheKey(), desired, c.CreateSess.Path))
}

// SubmitUpdate issues UpdateResource for the validated patch. The
// session/temp file are retained until the async result lands (a synchronous
// or async rejection reopens the editor; success clears them).
func (c *Component) SubmitUpdate(h Host) tea.Cmd {
	if c.EditSess.Patch == "" {
		c.CancelEdit(h, "edit cancelled")
		return nil
	}
	snap := h.Snapshot()
	typ, id, patch := c.EditSess.TypeName, c.EditSess.Identifier, c.EditSess.Patch
	ref := c.EditSess.ResourceRef(snap.Scope)
	mut, err := h.Mutator(ref.Scope)
	if err != nil {
		c.CancelEdit(h, "")
		h.ShowError("Could not update resource", "UpdateResource", typ, ref.Scope, err,
			ErrorField{Label: "identifier", Value: id})
		return nil
	}
	h.OpenOverlay(OverlayNone)
	h.SetStatus("updating " + id + "…")
	return tea.Batch(h.SetBusy(true), UpdateResourceCmd(mut, snap.Gen, typ, ref.Scope.CacheKey(), id, patch, c.EditSess.Path))
}

// afterUpdate refreshes the UI after a successful update: it invalidates the
// resource's cached detail, then refreshes the open detail view in place when
// we're on it, else re-pages the whole list.
func (c *Component) afterUpdate(h Host, ref browse.Ref) tea.Cmd {
	snap := h.Snapshot()
	ref = ref.WithScopeFallback(snap.Scope)
	sess := h.Session()
	if sess.Fetch != nil && ref.Identifier != "" {
		sess.Fetch.Invalidate(ref.Scope.CacheKey(), snap.TypeName, ref.Identifier)
	}
	if h.BodySurface() == BodyDetail && h.Browse().Detail.Ref(snap.Scope).Matches(ref) {
		return h.Browse().Detail.Refresh(h)
	}
	return h.Reload()
}

// acceptMutationResult guards a delivered mutation result against the live
// browse context AND the owning session: gen/type always; a create/update
// additionally matches its session's temp path and resolved scope, so a
// superseded session's result is dropped (and its temp file cleaned by the
// caller).
func (c *Component) acceptMutationResult(h Host, op MutationOp, gen int, scopeKey, typeName, sourcePath string) bool {
	snap := h.Snapshot()
	if !snap.HasSession || gen != snap.Gen || typeName != snap.TypeName {
		return false
	}
	if op == MutationCreate {
		if c.CreateSess.Active {
			if c.CreateSess.Path != sourcePath {
				return false
			}
			return scopeKey == c.CreateSess.Scope(snap.Scope).CacheKey()
		}
		return scopeKey == snap.Scope.CacheKey()
	}
	if op != MutationUpdate {
		return scopeKey == snap.Scope.CacheKey()
	}
	if !c.EditSess.Active {
		return false
	}
	if c.EditSess.Path != sourcePath {
		return false
	}
	return scopeKey == c.EditSess.ResourceRef(snap.Scope).Scope.CacheKey()
}

func mutationErrorTitle(op MutationOp, identifier string) string {
	title := "Create failed"
	if op == MutationUpdate {
		title = "Update failed"
	}
	if identifier != "" {
		title += ": " + identifier
	}
	return title
}

func mutationErrorOperation(op MutationOp) string {
	if op == MutationUpdate {
		return "UpdateResource"
	}
	return "CreateResource"
}
