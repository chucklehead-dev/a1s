package mutate

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// OpenEdit starts the k9s-style edit (update) flow for the active resource:
// the open detail resource on the detail screen, else the selected list row.
// It loads the FRESH current state plus the type description, then opens the
// current state in $EDITOR. No-op with no target.
func (c *Component) OpenEdit(h Host) tea.Cmd {
	snap := h.Snapshot()
	if !snap.HasSession {
		return nil
	}
	ref := h.ActiveRef().WithScopeFallback(snap.Scope)
	if ref.Identifier == "" {
		return nil
	}
	getter, err := h.PriorityDetailGetter(ref.Scope)
	if err != nil {
		h.ShowError("Could not edit resource", "GetResource", snap.TypeName, ref.Scope, err,
			ErrorField{Label: "identifier", Value: ref.Identifier})
		return nil
	}
	describer, err := h.SchemaDescriberFor(ref.Scope)
	if err != nil {
		h.ShowError("Could not edit resource", "DescribeType", snap.TypeName, ref.Scope, err,
			ErrorField{Label: "identifier", Value: ref.Identifier})
		return nil
	}
	c.ClearEditSession() // drop any prior session (and its temp file) first
	c.EditSess = EditSession{
		Active:     true,
		Pending:    true,
		TypeName:   snap.TypeName,
		Ref:        ref,
		ScopeKey:   ref.Scope.CacheKey(),
		Identifier: ref.Identifier,
	}
	h.SetStatus("loading " + ref.Identifier + "…")
	return tea.Batch(h.SetBusy(true),
		LoadEditCmd(getter, describer, c.Session.Types, snap.TypeName, ref.Identifier, ref.Scope.CacheKey()))
}

// HandleEditReady consumes the current-state + schema load for an edit and
// opens $EDITOR. It is guarded against a stale/superseded session (different
// scope/type/identifier, or no longer the pending edit). A load error or an
// empty current state cancels the edit.
func (c *Component) HandleEditReady(h Host, msg EditReadyMsg) tea.Cmd {
	snap := h.Snapshot()
	if !c.EditSess.Active || !c.EditSess.Pending || !snap.HasSession ||
		msg.ScopeKey != c.EditSess.ScopeKey || msg.TypeName != c.EditSess.TypeName ||
		msg.Identifier != c.EditSess.Identifier {
		return nil
	}
	if msg.Err != nil {
		ref := c.EditSess.ResourceRef(snap.Scope)
		c.CancelEdit(h, "")
		h.ShowError("Could not load resource for editing", "GetResource", msg.TypeName, ref.Scope, msg.Err,
			ErrorField{Label: "identifier", Value: msg.Identifier})
		return nil
	}
	if strings.TrimSpace(msg.Current) == "" {
		ref := c.EditSess.ResourceRef(snap.Scope)
		c.CancelEdit(h, "")
		h.ShowError("Could not load resource for editing", "GetResource", msg.TypeName, ref.Scope,
			errors.New("resource has no current state to edit"),
			ErrorField{Label: "identifier", Value: msg.Identifier})
		return nil
	}
	parsed, _ := props.ParseSchemaForCreate(msg.Schema)
	c.EditSess.Schema = msg.Schema
	c.EditSess.Parsed = parsed
	c.EditSess.Provisioning = msg.Provisioning
	c.EditSess.Current = msg.Current
	// Cache the description for reuse by create/columns/edit (mirrors the
	// CreateSchemaLoadedMsg handler; only on a real result, no negative
	// caching).
	if msg.Schema != "" || msg.Provisioning != "" {
		ref := c.EditSess.ResourceRef(snap.Scope)
		c.Session.SchemaCache[browse.SchemaKeyFor(ref.Scope, msg.TypeName)] = SchemaEntry{Raw: msg.Schema, Parsed: parsed, Provisioning: msg.Provisioning}
	}
	return c.startEditEditor(h)
}

// startEditEditor writes the current-state edit document to a temp file and
// opens it in $EDITOR. The document's hash is recorded as the session
// baseline so that closing the editor WITHOUT any edit cancels immediately
// (rather than validating to a no-op via the service).
func (c *Component) startEditEditor(h Host) tea.Cmd {
	header := "# edit " + c.EditSess.TypeName + " — " + c.EditSess.Identifier + "\n" +
		"# save & close to review the diff; clear the file (or make no change) to cancel\n"
	body := header + props.BuildEditDocument(c.EditSess.Current, c.EditSess.Parsed)
	return startEditorDocument(h, "edit", body,
		func(status string) { c.CancelEdit(h, status) },
		func(path, hash string) {
			c.EditSess.Path = path
			c.EditSess.LastHash = hash
			c.EditSess.Pending = false
		})
}

// handleEditEditorClosed processes the editor exit for an edit: read the
// file, validate it against the current state + schema, and either reopen the
// editor (errors annotated in-file) or open the update confirmation (diff +
// patch). An empty document, an unchanged document, or a no-op edit cancels.
// Mirrors handleCreateEditorClosed.
func (c *Component) handleEditEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	return handleEditorWorkflowClosed(msg, editorCloseWorkflow{
		active:          c.EditSess.Active,
		path:            c.EditSess.Path,
		lastHash:        c.EditSess.LastHash,
		emptyStatus:     "edit cancelled",
		unchangedStatus: "edit cancelled (no changes)",
		cancel:          func(status string) { c.CancelEdit(h, status) },
		validate: func(body string) tea.Cmd {
			desired, patch, verr := props.ValidateUpdate(body, c.EditSess.Current, c.EditSess.Schema, c.EditSess.Parsed)
			if verr != nil {
				if errors.Is(verr, props.ErrNoChanges) {
					c.CancelEdit(h, "edit cancelled (no changes)")
					return nil
				}
				return c.ReopenEditWithError(h, verr.Error())
			}
			c.EditSess.Desired = desired
			c.EditSess.Patch = patch
			c.Confirm.OpenUpdate(c.EditSess.TypeName, c.EditSess.Identifier,
				props.PropertiesToYAML(c.EditSess.Current), props.PropertiesToYAML(desired),
				patch, c.EditSess.Provisioning == provisioningImmutable)
			h.OpenOverlay(OverlayConfirm)
			return nil
		},
	})
}

// ReopenEditWithError annotates errMsg into the edit temp file and reopens
// $EDITOR, recording the body hash so an unchanged reopen cancels.
func (c *Component) ReopenEditWithError(h Host, errMsg string) tea.Cmd {
	return reopenEditorWithError(h, c.EditSess.Path, errMsg,
		func(status string) { c.CancelEdit(h, status) },
		func(hash string) { c.EditSess.LastHash = hash })
}

// EditAgainUpdate reopens the edit temp file in $EDITOR from the update
// confirm.
func (c *Component) EditAgainUpdate(h Host) tea.Cmd {
	if c.EditSess.Path == "" {
		return nil
	}
	h.OpenOverlay(OverlayNone)
	h.SetStatus("")
	return EditorCmd(c.EditSess.Path)
}

// CancelEdit aborts the edit flow: remove the temp file, clear the session,
// close the overlay, and set a status. Mirrors CancelCreate.
func (c *Component) CancelEdit(h Host, status string) {
	c.ClearEditSession()
	h.CloseOverlay()
	h.SetStatus(status)
}

// ClearEditSession removes the edit temp file (if any) and resets the
// session.
func (c *Component) ClearEditSession() {
	RemoveIfTemp(c.EditSess.Path)
	c.EditSess = EditSession{}
}
