package main

import (
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/props"
)

type editorCloseWorkflow struct {
	active          bool
	path            string
	lastHash        string
	emptyStatus     string
	unchangedStatus string
	cancel          func(string)
	validate        func(body string) tea.Cmd
}

func (m *model) startEditorDocument(kind, body string, cancel func(string), setSessionFile func(path, hash string)) tea.Cmd {
	path, err := editbuf.WriteTempFile(kind, body)
	if err != nil {
		cancel("⚠ could not create temp file: " + err.Error())
		return nil
	}
	setSessionFile(path, editbuf.BodyHash(body))
	m.status = ""
	m.spinnerActive = false
	return editResourceCmd(path)
}

func (m *model) handleEditorWorkflowClosed(msg editorClosedMsg, w editorCloseWorkflow) tea.Cmd {
	if !w.active || w.path == "" || msg.Path != w.path {
		return nil
	}
	if msg.Err != nil {
		w.cancel("⚠ editor failed: " + msg.Err.Error())
		return nil
	}
	raw, err := os.ReadFile(msg.Path)
	if err != nil {
		w.cancel("⚠ could not read edited file: " + err.Error())
		return nil
	}
	body := editbuf.StripErrorBlock(string(raw))
	if strings.TrimSpace(body) == "" {
		w.cancel(w.emptyStatus)
		return nil
	}
	if w.lastHash != "" && editbuf.BodyHash(body) == w.lastHash {
		w.cancel(w.unchangedStatus)
		return nil
	}
	return w.validate(body)
}

func (m *model) reopenEditorWithError(path, errMsg string, cancel func(string), setLastHash func(string)) tea.Cmd {
	raw, err := os.ReadFile(path)
	if err != nil {
		cancel("⚠ could not read edited file: " + err.Error())
		return nil
	}
	body := editbuf.StripErrorBlock(string(raw))
	if err := os.WriteFile(path, []byte(editbuf.AnnotateErrors(body, errMsg)), 0o600); err != nil {
		cancel("⚠ could not write file: " + err.Error())
		return nil
	}
	setLastHash(editbuf.BodyHash(body))
	m.overlay = overlayNone
	m.status = "validation failed; reopening editor"
	m.spinnerActive = false
	m.propagateSize()
	return editResourceCmd(path)
}

// openCreate starts the k9s-style create flow for the current resource type:
// build a YAML skeleton from the type schema and open it in $EDITOR. When the
// schema isn't cached yet it loads it first (the createSchemaLoadedMsg handler
// then launches the editor).
func (m *model) openCreate() tea.Cmd {
	if m.aws == nil {
		return nil
	}
	if m.activeGroupScopeID != "" {
		return m.openCreateTargetSelection()
	}
	return m.openCreateForScope(m.browseScope())
}

func (m *model) openCreateTargetSelection() tea.Cmd {
	if len(m.activeGroupMembers) == 0 {
		m.status = "⚠ no region scopes available for create"
		return nil
	}
	m.overlay = overlayCreateTarget
	m.status = ""
	cmd := m.createTarget.open(m)
	m.propagateSize()
	return cmd
}

func (m *model) openCreateForScope(scope browseScope) tea.Cmd {
	if m.aws == nil {
		return nil
	}
	scope = scope.WithFallback(m.browseScope())
	describer, err := m.schemaDescriberForScope(scope)
	if err != nil {
		m.showErrorModal("Could not create resource", err, m.resourceErrorFields("DescribeType", m.aws.typeName, scope)...)
		return nil
	}
	// Drop any prior session (and its temp file) before starting a new one.
	m.clearCreateSession()
	m.mutate.CreateSess = mutate.CreateSession{
		Active:      true,
		TypeName:    m.aws.typeName,
		TargetScope: scope,
		ScopeKey:    scope.CacheKey(),
	}
	if entry, ok := m.mutate.Session.SchemaCache[schemaKeyForScope(scope, m.aws.typeName)]; ok {
		if m.blockNonProvisionable(entry.Provisioning, m.aws.typeName) {
			return nil
		}
		m.mutate.CreateSess.Schema = entry.Raw
		m.mutate.CreateSess.Parsed = entry.Parsed
		return m.startCreateEditor()
	}
	m.mutate.CreateSess.Pending = true
	m.status = "loading schema…"
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, loadCreateSchemaCmd(describer, m.typeStore, m.aws.typeName, scope.CacheKey()))
}

// startCreateEditor writes the skeleton to a temp file and opens it in $EDITOR.
// It records the skeleton's hash as the session baseline so that closing the
// editor WITHOUT any edit cancels immediately (rather than validating the
// placeholder skeleton, failing, and reopening with errors).
func (m *model) startCreateEditor() tea.Cmd {
	skeleton := props.BuildCreateSkeleton(m.mutate.CreateSess.Parsed)
	return m.startEditorDocument("create", skeleton, m.cancelCreate, func(path, hash string) {
		m.mutate.CreateSess.Path = path
		m.mutate.CreateSess.LastHash = hash
		m.mutate.CreateSess.Pending = false
	})
}

// handleEditorClosed processes the editor exit for a create: read the file,
// validate it, and either reopen the editor (errors annotated in-file) or open
// the submit confirmation. A stale close (different session/path), an empty
// document, or an unchanged document after an errored reopen cancels the create.
func (m *model) handleEditorClosed(msg editorClosedMsg) tea.Cmd {
	return m.handleEditorWorkflowClosed(msg, editorCloseWorkflow{
		active:          m.mutate.CreateSess.Active,
		path:            m.mutate.CreateSess.Path,
		lastHash:        m.mutate.CreateSess.LastHash,
		emptyStatus:     "create cancelled",
		unchangedStatus: "create cancelled (no changes)",
		cancel:          m.cancelCreate,
		validate: func(body string) tea.Cmd {
			desired, verr := props.ValidateCreate(body, m.mutate.CreateSess.Schema, m.mutate.CreateSess.Parsed)
			if verr != nil {
				return m.reopenCreateWithError(verr.Error())
			}
			m.mutate.CreateSess.Desired = desired
			m.overlay = overlayConfirm
			// Summarise the populated properties for the confirmation.
			m.mutate.Confirm.OpenCreate(m.mutate.CreateSess.TypeName, props.PropertiesToYAML(desired))
			m.propagateSize()
			return nil
		},
	})
}

// reopenCreateWithError annotates errMsg into the create temp file and reopens
// $EDITOR, recording the body hash so an unchanged reopen cancels.
func (m *model) reopenCreateWithError(errMsg string) tea.Cmd {
	return m.reopenEditorWithError(m.mutate.CreateSess.Path, errMsg, m.cancelCreate, func(hash string) {
		m.mutate.CreateSess.LastHash = hash
	})
}

// editAgain reopens the create temp file in $EDITOR from the submit confirmation.
func (m *model) editAgain() tea.Cmd {
	if m.mutate.CreateSess.Path == "" {
		return nil
	}
	m.overlay = overlayNone
	m.status = ""
	m.propagateSize()
	return editResourceCmd(m.mutate.CreateSess.Path)
}

// cancelCreate aborts the create flow: remove the temp file, clear the session,
// close the overlay, and set a status.
func (m *model) cancelCreate(status string) {
	m.clearCreateSession()
	m.overlay = overlayNone
	m.spinnerActive = false
	m.status = status
	m.propagateSize()
}

// clearCreateSession removes the create temp file (if any) and resets the
// session to its zero value.
func (m *model) clearCreateSession() {
	removeIfTemp(m.mutate.CreateSess.Path)
	m.mutate.CreateSess = mutate.CreateSession{}
}

// CFN ProvisioningType values that gate the write flows: a NON_PROVISIONABLE type
// can't be created via CloudControl (block create); an IMMUTABLE type is replaced
// (delete + recreate) on any change (warn on edit). Compared as plain strings;
// the describer stores string(cftypes.ProvisioningType).
const (
	provisioningNonProvisionable = "NON_PROVISIONABLE"
	provisioningImmutable        = "IMMUTABLE"
)

// blockNonProvisionable cancels an in-flight create when the type cannot be
// provisioned through CloudControl, setting an explanatory status. Returns true
// when it blocked (the caller must not launch the editor).
func (m *model) blockNonProvisionable(provisioning, typeName string) bool {
	if provisioning != provisioningNonProvisionable {
		return false
	}
	m.cancelCreate("⚠ " + typeName + " is not provisionable and cannot be created via CloudControl")
	return true
}

// openEdit starts the k9s-style edit (update) flow for the active resource: the
// open detail resource on the detail screen, else the selected list row. It loads
// the FRESH current state plus the type description, then opens the current state
// in $EDITOR. No-op with no target.
func (m *model) openEdit() tea.Cmd {
	if m.aws == nil {
		return nil
	}
	ref := m.activeResourceRef().WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return nil
	}
	getter, err := m.priorityDetailGetterForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not edit resource", err,
			m.resourceErrorFields("GetResource", m.aws.typeName, ref.Scope, errorModalField{Label: "identifier", Value: ref.Identifier})...)
		return nil
	}
	describer, err := m.schemaDescriberForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not edit resource", err,
			m.resourceErrorFields("DescribeType", m.aws.typeName, ref.Scope, errorModalField{Label: "identifier", Value: ref.Identifier})...)
		return nil
	}
	m.clearEditSession() // drop any prior session (and its temp file) first
	m.mutate.EditSess = mutate.EditSession{
		Active:     true,
		Pending:    true,
		TypeName:   m.aws.typeName,
		Ref:        ref,
		ScopeKey:   ref.Scope.CacheKey(),
		Identifier: ref.Identifier,
	}
	m.status = "loading " + ref.Identifier + "…"
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick,
		loadEditCmd(getter, describer, m.typeStore, m.aws.typeName, ref.Identifier, ref.Scope.CacheKey()))
}

// handleEditReady consumes the current-state + schema load for an edit and opens
// $EDITOR. It is guarded against a stale/superseded session (different
// scope/type/identifier, or no longer the pending edit). A load error or an empty
// current state cancels the edit.
func (m *model) handleEditReady(msg editReadyMsg) tea.Cmd {
	if !m.mutate.EditSess.Active || !m.mutate.EditSess.Pending || m.aws == nil ||
		msg.ScopeKey != m.mutate.EditSess.ScopeKey || msg.TypeName != m.mutate.EditSess.TypeName ||
		msg.Identifier != m.mutate.EditSess.Identifier {
		return nil
	}
	if msg.Err != nil {
		ref := m.mutate.EditSess.ResourceRef(m.browseScope())
		m.cancelEdit("")
		m.showErrorModal("Could not load resource for editing", msg.Err,
			m.resourceErrorFields("GetResource", msg.TypeName, ref.Scope, errorModalField{Label: "identifier", Value: msg.Identifier})...)
		return nil
	}
	if strings.TrimSpace(msg.Current) == "" {
		ref := m.mutate.EditSess.ResourceRef(m.browseScope())
		m.cancelEdit("")
		m.showErrorModal("Could not load resource for editing", errors.New("resource has no current state to edit"),
			m.resourceErrorFields("GetResource", msg.TypeName, ref.Scope, errorModalField{Label: "identifier", Value: msg.Identifier})...)
		return nil
	}
	parsed, _ := props.ParseSchemaForCreate(msg.Schema)
	m.mutate.EditSess.Schema = msg.Schema
	m.mutate.EditSess.Parsed = parsed
	m.mutate.EditSess.Provisioning = msg.Provisioning
	m.mutate.EditSess.Current = msg.Current
	// Cache the description for reuse by create/columns/edit (mirrors the
	// createSchemaLoadedMsg handler; only on a real result, no negative caching).
	if msg.Schema != "" || msg.Provisioning != "" {
		ref := m.mutate.EditSess.ResourceRef(m.browseScope())
		m.mutate.Session.SchemaCache[schemaKeyForScope(ref.Scope, msg.TypeName)] = mutate.SchemaEntry{Raw: msg.Schema, Parsed: parsed, Provisioning: msg.Provisioning}
	}
	return m.startEditEditor()
}

// startEditEditor writes the current-state edit document to a temp file and opens
// it in $EDITOR. The document's hash is recorded as the session baseline so that
// closing the editor WITHOUT any edit cancels immediately (rather than validating
// to a no-op via the service).
func (m *model) startEditEditor() tea.Cmd {
	header := "# edit " + m.mutate.EditSess.TypeName + " — " + m.mutate.EditSess.Identifier + "\n" +
		"# save & close to review the diff; clear the file (or make no change) to cancel\n"
	body := header + props.BuildEditDocument(m.mutate.EditSess.Current, m.mutate.EditSess.Parsed)
	return m.startEditorDocument("edit", body, m.cancelEdit, func(path, hash string) {
		m.mutate.EditSess.Path = path
		m.mutate.EditSess.LastHash = hash
		m.mutate.EditSess.Pending = false
	})
}

// handleEditEditorClosed processes the editor exit for an edit: read the file,
// validate it against the current state + schema, and either reopen the editor
// (errors annotated in-file) or open the update confirmation (diff + patch). An
// empty document, an unchanged document, or a no-op edit cancels. Mirrors
// handleEditorClosed (create).
func (m *model) handleEditEditorClosed(msg editorClosedMsg) tea.Cmd {
	return m.handleEditorWorkflowClosed(msg, editorCloseWorkflow{
		active:          m.mutate.EditSess.Active,
		path:            m.mutate.EditSess.Path,
		lastHash:        m.mutate.EditSess.LastHash,
		emptyStatus:     "edit cancelled",
		unchangedStatus: "edit cancelled (no changes)",
		cancel:          m.cancelEdit,
		validate: func(body string) tea.Cmd {
			desired, patch, verr := props.ValidateUpdate(body, m.mutate.EditSess.Current, m.mutate.EditSess.Schema, m.mutate.EditSess.Parsed)
			if verr != nil {
				if errors.Is(verr, props.ErrNoChanges) {
					m.cancelEdit("edit cancelled (no changes)")
					return nil
				}
				return m.reopenEditWithError(verr.Error())
			}
			m.mutate.EditSess.Desired = desired
			m.mutate.EditSess.Patch = patch
			m.overlay = overlayConfirm
			m.mutate.Confirm.OpenUpdate(m.mutate.EditSess.TypeName, m.mutate.EditSess.Identifier,
				props.PropertiesToYAML(m.mutate.EditSess.Current), props.PropertiesToYAML(desired),
				patch, m.mutate.EditSess.Provisioning == provisioningImmutable)
			m.propagateSize()
			return nil
		},
	})
}

// reopenEditWithError annotates errMsg into the edit temp file and reopens
// $EDITOR, recording the body hash so an unchanged reopen cancels.
func (m *model) reopenEditWithError(errMsg string) tea.Cmd {
	return m.reopenEditorWithError(m.mutate.EditSess.Path, errMsg, m.cancelEdit, func(hash string) {
		m.mutate.EditSess.LastHash = hash
	})
}

// editAgainUpdate reopens the edit temp file in $EDITOR from the update confirm.
func (m *model) editAgainUpdate() tea.Cmd {
	if m.mutate.EditSess.Path == "" {
		return nil
	}
	m.overlay = overlayNone
	m.status = ""
	m.propagateSize()
	return editResourceCmd(m.mutate.EditSess.Path)
}

// cancelEdit aborts the edit flow: remove the temp file, clear the session, close
// the overlay, and set a status. Mirrors cancelCreate.
func (m *model) cancelEdit(status string) {
	m.clearEditSession()
	m.overlay = overlayNone
	m.spinnerActive = false
	m.status = status
	m.propagateSize()
}

// clearEditSession removes the edit temp file (if any) and resets the session.
func (m *model) clearEditSession() {
	removeIfTemp(m.mutate.EditSess.Path)
	m.mutate.EditSess = mutate.EditSession{}
}
