package mutate

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// OpenCreate starts the k9s-style create flow for the current resource type:
// build a YAML skeleton from the type schema and open it in $EDITOR. When the
// schema isn't cached yet it loads it first (the CreateSchemaLoadedMsg
// handler then launches the editor). Group browsing first picks the member
// scope to create in.
func (c *Component) OpenCreate(h Host) tea.Cmd {
	snap := h.Snapshot()
	if !snap.HasSession {
		return nil
	}
	if snap.Scope.GroupID != "" {
		return c.OpenCreateTargetSelection(h)
	}
	return c.OpenCreateForScope(h, snap.Scope)
}

// OpenCreateTargetSelection opens the member-scope picker for a group create.
func (c *Component) OpenCreateTargetSelection(h Host) tea.Cmd {
	if len(h.GroupMembers()) == 0 {
		h.SetStatus("⚠ no region scopes available for create")
		return nil
	}
	cmd := c.CreateTarget.Open(h)
	h.OpenOverlay(OverlayCreateTarget)
	h.SetStatus("")
	return cmd
}

// OpenCreateForScope starts the create flow against one concrete scope.
func (c *Component) OpenCreateForScope(h Host, scope browse.Scope) tea.Cmd {
	snap := h.Snapshot()
	if !snap.HasSession {
		return nil
	}
	scope = scope.WithFallback(snap.Scope)
	describer, err := h.SchemaDescriberFor(scope)
	if err != nil {
		h.ShowError("Could not create resource", "DescribeType", snap.TypeName, scope, err)
		return nil
	}
	// Drop any prior session (and its temp file) before starting a new one.
	c.ClearCreateSession()
	c.CreateSess = CreateSession{
		Active:      true,
		TypeName:    snap.TypeName,
		TargetScope: scope,
		ScopeKey:    scope.CacheKey(),
	}
	if entry, ok := c.Session.SchemaCache[browse.SchemaKeyFor(scope, snap.TypeName)]; ok {
		if c.blockNonProvisionable(h, entry.Provisioning, snap.TypeName) {
			return nil
		}
		c.CreateSess.Schema = entry.Raw
		c.CreateSess.Parsed = entry.Parsed
		return c.StartCreateEditor(h)
	}
	c.CreateSess.Pending = true
	h.SetStatus("loading schema…")
	return tea.Batch(h.SetBusy(true), LoadCreateSchemaCmd(describer, c.Session.Types, snap.TypeName, scope.CacheKey()))
}

// startCreateEditor writes the skeleton to a temp file and opens it in
// $EDITOR. It records the skeleton's hash as the session baseline so that
// closing the editor WITHOUT any edit cancels immediately (rather than
// validating the placeholder skeleton, failing, and reopening with errors).
func (c *Component) StartCreateEditor(h Host) tea.Cmd {
	skeleton := props.BuildCreateSkeleton(c.CreateSess.Parsed)
	return startEditorDocument(h, "create", skeleton,
		func(status string) { c.CancelCreate(h, status) },
		func(path, hash string) {
			c.CreateSess.Path = path
			c.CreateSess.LastHash = hash
			c.CreateSess.Pending = false
		})
}

// handleCreateEditorClosed processes the editor exit for a create: read the
// file, validate it, and either reopen the editor (errors annotated in-file)
// or open the submit confirmation. A stale close (different session/path), an
// empty document, or an unchanged document after an errored reopen cancels
// the create.
func (c *Component) handleCreateEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	return handleEditorWorkflowClosed(msg, editorCloseWorkflow{
		active:          c.CreateSess.Active,
		path:            c.CreateSess.Path,
		lastHash:        c.CreateSess.LastHash,
		emptyStatus:     "create cancelled",
		unchangedStatus: "create cancelled (no changes)",
		cancel:          func(status string) { c.CancelCreate(h, status) },
		validate: func(body string) tea.Cmd {
			desired, verr := props.ValidateCreate(body, c.CreateSess.Schema, c.CreateSess.Parsed)
			if verr != nil {
				return c.ReopenCreateWithError(h, verr.Error())
			}
			c.CreateSess.Desired = desired
			// Summarise the populated properties for the confirmation.
			c.Confirm.OpenCreate(c.CreateSess.TypeName, props.PropertiesToYAML(desired))
			h.OpenOverlay(OverlayConfirm)
			return nil
		},
	})
}

// ReopenCreateWithError annotates errMsg into the create temp file and
// reopens $EDITOR, recording the body hash so an unchanged reopen cancels.
func (c *Component) ReopenCreateWithError(h Host, errMsg string) tea.Cmd {
	return reopenEditorWithError(h, c.CreateSess.Path, errMsg,
		func(status string) { c.CancelCreate(h, status) },
		func(hash string) { c.CreateSess.LastHash = hash })
}

// EditAgain reopens the create temp file in $EDITOR from the submit
// confirmation.
func (c *Component) EditAgain(h Host) tea.Cmd {
	if c.CreateSess.Path == "" {
		return nil
	}
	h.OpenOverlay(OverlayNone)
	h.SetStatus("")
	return EditorCmd(c.CreateSess.Path)
}

// CancelCreate aborts the create flow: remove the temp file, clear the
// session, close the overlay, and set a status.
func (c *Component) CancelCreate(h Host, status string) {
	c.ClearCreateSession()
	h.CloseOverlay()
	h.SetStatus(status)
}

// ClearCreateSession removes the create temp file (if any) and resets the
// session to its zero value.
func (c *Component) ClearCreateSession() {
	RemoveIfTemp(c.CreateSess.Path)
	c.CreateSess = CreateSession{}
}

// blockNonProvisionable cancels an in-flight create when the type cannot be
// provisioned through CloudControl, setting an explanatory status. Returns
// true when it blocked (the caller must not launch the editor).
func (c *Component) blockNonProvisionable(h Host, provisioning, typeName string) bool {
	if provisioning != provisioningNonProvisionable {
		return false
	}
	c.CancelCreate(h, "⚠ "+typeName+" is not provisionable and cannot be created via CloudControl")
	return true
}

// HandleCreateSchemaLoaded caches a delivered type description and, when the
// pending create awaited it, launches the editor. The type description is a
// pure function of (scope, type); the guard is on both (no gen).
func (c *Component) HandleCreateSchemaLoaded(h Host, msg CreateSchemaLoadedMsg) tea.Cmd {
	snap := h.Snapshot()
	if !snap.HasSession || msg.TypeName != snap.TypeName {
		return nil
	}
	if c.CreateSess.Active {
		if msg.ScopeKey != c.CreateSess.ScopeKey {
			return nil
		}
	} else if msg.ScopeKey != snap.Scope.CacheKey() {
		return nil
	}
	parsed, _ := props.ParseSchemaForCreate(msg.Schema)
	if msg.Schema != "" || msg.Provisioning != "" {
		scope := browse.ScopeFromCacheKey(msg.ScopeKey).WithFallback(snap.Scope)
		c.Session.SchemaCache[browse.SchemaKeyFor(scope, msg.TypeName)] = SchemaEntry{Raw: msg.Schema, Parsed: parsed, Provisioning: msg.Provisioning}
	}
	if c.CreateSess.Active && c.CreateSess.Pending && c.CreateSess.TypeName == msg.TypeName {
		if c.blockNonProvisionable(h, msg.Provisioning, msg.TypeName) {
			return nil
		}
		c.CreateSess.Schema = msg.Schema
		c.CreateSess.Parsed = parsed
		return c.StartCreateEditor(h)
	}
	return nil
}
