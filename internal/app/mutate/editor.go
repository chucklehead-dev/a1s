package mutate

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
)

// CFN ProvisioningType values that gate the write flows: a NON_PROVISIONABLE
// type can't be created via CloudControl (block create); an IMMUTABLE type is
// replaced (delete + recreate) on any change (warn on edit). Compared as
// plain strings; the describer stores string(cftypes.ProvisioningType).
const (
	provisioningNonProvisionable = "NON_PROVISIONABLE"
	provisioningImmutable        = "IMMUTABLE"
)

// editorCloseWorkflow is the shared shape of "the editor exited" handling for
// the create and edit flows: stale-close/path matching, the empty and
// unchanged cancel paths, and the flow-specific validation continuation.
type editorCloseWorkflow struct {
	active          bool
	path            string
	lastHash        string
	emptyStatus     string
	unchangedStatus string
	cancel          func(string)
	validate        func(body string) tea.Cmd
}

// startEditorDocument writes body to a kind-namespaced temp file, records the
// session file + baseline hash through setSessionFile, and opens $EDITOR.
func startEditorDocument(h Host, kind, body string, cancel func(string), setSessionFile func(path, hash string)) tea.Cmd {
	path, err := editbuf.WriteTempFile(kind, body)
	if err != nil {
		cancel("⚠ could not create temp file: " + err.Error())
		return nil
	}
	setSessionFile(path, editbuf.BodyHash(body))
	h.SetStatus("")
	h.SetBusy(false)
	return EditorCmd(path)
}

// handleEditorWorkflowClosed processes one editor exit against the owning
// flow's workflow descriptor. Stale matching is by session path — the
// documented exception to stamp-based staleness (see docs/ARCHITECTURE.md).
func handleEditorWorkflowClosed(msg EditorClosedMsg, w editorCloseWorkflow) tea.Cmd {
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

// reopenEditorWithError annotates errMsg into the flow's temp file and
// reopens $EDITOR, recording the body hash so an unchanged reopen cancels.
func reopenEditorWithError(h Host, path, errMsg string, cancel func(string), setLastHash func(string)) tea.Cmd {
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
	h.OpenOverlay(OverlayNone)
	h.SetStatus("validation failed; reopening editor")
	h.SetBusy(false)
	return EditorCmd(path)
}

// HandleEditorClosed routes one editor exit to the flow that owns the temp
// path; unmatched paths are stale and ignored by the create handler.
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	if c.EditSess.Active && msg.Path == c.EditSess.Path {
		return c.handleEditEditorClosed(h, msg)
	}
	return c.handleCreateEditorClosed(h, msg)
}
