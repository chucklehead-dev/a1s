package main

import (
	"errors"
	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"os"
	"path/filepath"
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
	if !w.active || w.path == "" || msg.path != w.path {
		return nil
	}
	if msg.err != nil {
		w.cancel("⚠ editor failed: " + msg.err.Error())
		return nil
	}
	raw, err := os.ReadFile(msg.path)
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
	m.createSess = createSession{
		active:      true,
		typeName:    m.aws.typeName,
		targetScope: scope,
		scopeKey:    scope.CacheKey(),
	}
	if entry, ok := m.createSchemaCache[schemaKeyForScope(scope, m.aws.typeName)]; ok {
		if m.blockNonProvisionable(entry.provisioning, m.aws.typeName) {
			return nil
		}
		m.createSess.schema = entry.raw
		m.createSess.parsed = entry.parsed
		return m.startCreateEditor()
	}
	m.createSess.pending = true
	m.status = "loading schema…"
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, loadCreateSchemaCmd(describer, m.typeStore, m.aws.typeName, scope.CacheKey()))
}

// startCreateEditor writes the skeleton to a temp file and opens it in $EDITOR.
// It records the skeleton's hash as the session baseline so that closing the
// editor WITHOUT any edit cancels immediately (rather than validating the
// placeholder skeleton, failing, and reopening with errors).
func (m *model) startCreateEditor() tea.Cmd {
	skeleton := props.BuildCreateSkeleton(m.createSess.parsed)
	return m.startEditorDocument("create", skeleton, m.cancelCreate, func(path, hash string) {
		m.createSess.path = path
		m.createSess.lastHash = hash
		m.createSess.pending = false
	})
}

// handleEditorClosed processes the editor exit for a create: read the file,
// validate it, and either reopen the editor (errors annotated in-file) or open
// the submit confirmation. A stale close (different session/path), an empty
// document, or an unchanged document after an errored reopen cancels the create.
func (m *model) handleEditorClosed(msg editorClosedMsg) tea.Cmd {
	return m.handleEditorWorkflowClosed(msg, editorCloseWorkflow{
		active:          m.createSess.active,
		path:            m.createSess.path,
		lastHash:        m.createSess.lastHash,
		emptyStatus:     "create cancelled",
		unchangedStatus: "create cancelled (no changes)",
		cancel:          m.cancelCreate,
		validate: func(body string) tea.Cmd {
			desired, verr := props.ValidateCreate(body, m.createSess.schema, m.createSess.parsed)
			if verr != nil {
				return m.reopenCreateWithError(verr.Error())
			}
			m.createSess.desired = desired
			m.overlay = overlayConfirm
			// Summarise the populated properties for the confirmation.
			m.confirm.openCreate(m.createSess.typeName, props.PropertiesToYAML(desired))
			m.propagateSize()
			return nil
		},
	})
}

// reopenCreateWithError annotates errMsg into the create temp file and reopens
// $EDITOR, recording the body hash so an unchanged reopen cancels.
func (m *model) reopenCreateWithError(errMsg string) tea.Cmd {
	return m.reopenEditorWithError(m.createSess.path, errMsg, m.cancelCreate, func(hash string) {
		m.createSess.lastHash = hash
	})
}

// editAgain reopens the create temp file in $EDITOR from the submit confirmation.
func (m *model) editAgain() tea.Cmd {
	if m.createSess.path == "" {
		return nil
	}
	m.overlay = overlayNone
	m.status = ""
	m.propagateSize()
	return editResourceCmd(m.createSess.path)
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
	removeIfTemp(m.createSess.path)
	m.createSess = createSession{}
}

// removeIfTemp best-effort deletes a create/edit temp file by path, guarding
// against an empty path and anything that isn't one of our a1s-create-*.yaml /
// a1s-edit-*.yaml temp files (so a stale/foreign path can never delete an
// unrelated file).
func removeIfTemp(path string) {
	if path == "" {
		return
	}
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "a1s-create-") && !strings.HasPrefix(base, "a1s-edit-") {
		return
	}
	os.Remove(path)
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
	m.editSess = editSession{
		active:     true,
		pending:    true,
		typeName:   m.aws.typeName,
		ref:        ref,
		scopeKey:   ref.Scope.CacheKey(),
		identifier: ref.Identifier,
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
	if !m.editSess.active || !m.editSess.pending || m.aws == nil ||
		msg.scopeKey != m.editSess.scopeKey || msg.typeName != m.editSess.typeName ||
		msg.identifier != m.editSess.identifier {
		return nil
	}
	if msg.err != nil {
		ref := m.editSess.resourceRef(m.browseScope())
		m.cancelEdit("")
		m.showErrorModal("Could not load resource for editing", msg.err,
			m.resourceErrorFields("GetResource", msg.typeName, ref.Scope, errorModalField{Label: "identifier", Value: msg.identifier})...)
		return nil
	}
	if strings.TrimSpace(msg.current) == "" {
		ref := m.editSess.resourceRef(m.browseScope())
		m.cancelEdit("")
		m.showErrorModal("Could not load resource for editing", errors.New("resource has no current state to edit"),
			m.resourceErrorFields("GetResource", msg.typeName, ref.Scope, errorModalField{Label: "identifier", Value: msg.identifier})...)
		return nil
	}
	parsed, _ := props.ParseSchemaForCreate(msg.schema)
	m.editSess.schema = msg.schema
	m.editSess.parsed = parsed
	m.editSess.provisioning = msg.provisioning
	m.editSess.current = msg.current
	// Cache the description for reuse by create/columns/edit (mirrors the
	// createSchemaLoadedMsg handler; only on a real result, no negative caching).
	if msg.schema != "" || msg.provisioning != "" {
		ref := m.editSess.resourceRef(m.browseScope())
		m.createSchemaCache[schemaKeyForScope(ref.Scope, msg.typeName)] = createSchemaEntry{raw: msg.schema, parsed: parsed, provisioning: msg.provisioning}
	}
	return m.startEditEditor()
}

// startEditEditor writes the current-state edit document to a temp file and opens
// it in $EDITOR. The document's hash is recorded as the session baseline so that
// closing the editor WITHOUT any edit cancels immediately (rather than validating
// to a no-op via the service).
func (m *model) startEditEditor() tea.Cmd {
	header := "# edit " + m.editSess.typeName + " — " + m.editSess.identifier + "\n" +
		"# save & close to review the diff; clear the file (or make no change) to cancel\n"
	body := header + props.BuildEditDocument(m.editSess.current, m.editSess.parsed)
	return m.startEditorDocument("edit", body, m.cancelEdit, func(path, hash string) {
		m.editSess.path = path
		m.editSess.lastHash = hash
		m.editSess.pending = false
	})
}

// handleEditEditorClosed processes the editor exit for an edit: read the file,
// validate it against the current state + schema, and either reopen the editor
// (errors annotated in-file) or open the update confirmation (diff + patch). An
// empty document, an unchanged document, or a no-op edit cancels. Mirrors
// handleEditorClosed (create).
func (m *model) handleEditEditorClosed(msg editorClosedMsg) tea.Cmd {
	return m.handleEditorWorkflowClosed(msg, editorCloseWorkflow{
		active:          m.editSess.active,
		path:            m.editSess.path,
		lastHash:        m.editSess.lastHash,
		emptyStatus:     "edit cancelled",
		unchangedStatus: "edit cancelled (no changes)",
		cancel:          m.cancelEdit,
		validate: func(body string) tea.Cmd {
			desired, patch, verr := props.ValidateUpdate(body, m.editSess.current, m.editSess.schema, m.editSess.parsed)
			if verr != nil {
				if errors.Is(verr, props.ErrNoChanges) {
					m.cancelEdit("edit cancelled (no changes)")
					return nil
				}
				return m.reopenEditWithError(verr.Error())
			}
			m.editSess.desired = desired
			m.editSess.patch = patch
			m.overlay = overlayConfirm
			m.confirm.openUpdate(m.editSess.typeName, m.editSess.identifier,
				props.PropertiesToYAML(m.editSess.current), props.PropertiesToYAML(desired),
				patch, m.editSess.provisioning == provisioningImmutable)
			m.propagateSize()
			return nil
		},
	})
}

// reopenEditWithError annotates errMsg into the edit temp file and reopens
// $EDITOR, recording the body hash so an unchanged reopen cancels.
func (m *model) reopenEditWithError(errMsg string) tea.Cmd {
	return m.reopenEditorWithError(m.editSess.path, errMsg, m.cancelEdit, func(hash string) {
		m.editSess.lastHash = hash
	})
}

// editAgainUpdate reopens the edit temp file in $EDITOR from the update confirm.
func (m *model) editAgainUpdate() tea.Cmd {
	if m.editSess.path == "" {
		return nil
	}
	m.overlay = overlayNone
	m.status = ""
	m.propagateSize()
	return editResourceCmd(m.editSess.path)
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
	removeIfTemp(m.editSess.path)
	m.editSess = editSession{}
}
