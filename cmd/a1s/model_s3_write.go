package main

// S3 write flows (service-wave slice 2): the app-side orchestration of the `+`
// new-object editor round-trip, the `U` upload filepicker, the single-object
// `ctrl+s` export prompt, and the `ctrl+d` batch-delete confirmation. The
// cluster owns the key/path prompt + confirm surface state (svc/s3.WritePrompt);
// the editor ExecProcess and the filepicker overlay are app effects that live
// here. Each write is read-only-gated at the dispatch entry point.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	svcs3 "github.com/chucklehead-dev/a1s/internal/app/svc/s3"
	"github.com/chucklehead-dev/a1s/internal/tui/filepicker"
)

// s3WriteFlow holds the transient app-side state of an in-progress S3 write that
// spans an external handoff (editor / filepicker): the shared editor round-trip
// (editbuf.Flow: temp file, stale guard, cleanup) and the open filepicker. Both
// are cleared on completion or cancel.
type s3WriteFlow struct {
	editor     editbuf.Flow      // $EDITOR round-trip for a new object body
	picker     *filepicker.Model // open upload/export filepicker (nil when closed)
	pickerMode s3PickerMode
}

type s3PickerMode int

const (
	s3PickerNone s3PickerMode = iota
	s3PickerUpload
)

// s3EditorClosedMsg fires when the `+` $EDITOR exits. Path matches the live
// flow's temp file, exactly like invoke/mutate's path-match staleness exception
// (the modal/screen has not changed, but a generation guard cannot span the
// ExecProcess handoff).
type s3EditorClosedMsg struct {
	Path string
	Err  error
}

// --- + new object via $EDITOR ---

// dispatchS3NewObject opens $EDITOR seeded with the new-object template, then
// (on close) prompts for the key. Read-only-gated.
func (m *model) dispatchS3NewObject() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	if m.readOnlyGate() {
		return nil, true
	}
	cmd, err := m.s3Write.editor.Open("s3create", svcs3.NewObjectTemplate(), func(path string, execErr error) tea.Msg {
		return s3EditorClosedMsg{Path: path, Err: execErr}
	})
	if err != nil {
		m.showErrorModal("Could not open editor", err)
		return nil, true
	}
	return cmd, true
}

// handleS3EditorClosed reads the edited body back and opens the key prompt.
// A path mismatch (stale close) is dropped by the shared flow's guard; the
// temp file is removed on every matched outcome. No strip and no empty-body
// cancel: the buffer (sentinel "# key:" line included) is the object body
// verbatim, and an empty buffer is a valid empty object.
func (m *model) handleS3EditorClosed(msg s3EditorClosedMsg) tea.Cmd {
	res := m.s3Write.editor.Close(msg.Path, msg.Err, nil)
	switch res.Kind {
	case editbuf.ResultStale:
		return nil
	case editbuf.ResultEditorErr:
		m.showErrorModal("Editor failed", res.Err)
		return nil
	case editbuf.ResultReadErr:
		m.showErrorModal("Could not read edited object", res.Err)
		return nil
	}
	return m.s3.BeginNewObjectKey([]byte(res.Body))
}

// --- U upload via filepicker ---

// dispatchS3Upload opens the file-mode filepicker to choose a local file to
// upload. Read-only-gated.
func (m *model) dispatchS3Upload() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	if m.readOnlyGate() {
		return nil, true
	}
	fp := filepicker.New("", filepicker.ModeFile)
	m.s3Write.picker = &fp
	m.s3Write.pickerMode = s3PickerUpload
	m.setOverlay(overlayS3FilePicker)
	m.propagateSize()
	return fp.Init(), true
}

// updateS3FilePicker drives the open filepicker; on a selection it begins the
// upload key prompt, on cancel it closes the overlay.
func (m *model) updateS3FilePicker(msg tea.Msg) tea.Cmd {
	if m.s3Write.picker == nil {
		return nil
	}
	cmd := m.s3Write.picker.Update(msg)
	res := m.s3Write.picker.Result()
	if !res.Done {
		return cmd
	}
	path := res.Path
	cancelled := res.Cancelled
	m.s3Write.picker = nil
	m.s3Write.pickerMode = s3PickerNone
	m.closeOverlay()
	if cancelled || path == "" {
		m.status = "upload cancelled"
		return nil
	}
	return m.s3.BeginUploadKey(path)
}

// --- ctrl+s export ---

// dispatchS3Export exports the selected object (single) via a path prompt. Multi-
// marked directory export is a future extension; with marks set the operator is
// directed to the single-object flow. Export is a read action (no AWS mutation).
func (m *model) dispatchS3Export() (tea.Cmd, bool) {
	if !m.inS3Browser() {
		return nil, false
	}
	cmd, ok := m.s3.BeginExportPath()
	if !ok {
		m.status = "⚠ select an object to export"
		return nil, true
	}
	return cmd, true
}

// --- ctrl+d delete ---

// openS3DeleteConfirm opens the y/n confirmation over the marked objects.
func (m *model) openS3DeleteConfirm() tea.Cmd {
	if !m.s3.BeginDeleteConfirm() {
		return nil
	}
	return nil
}

// --- message routing ---

// handleS3Messages routes the svc/s3 cluster's async result + editor messages.
// The browser/object generation guards the AWS results inside the cluster; the
// editor close is path-matched here.
func (m *model) handleS3Messages(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case svcs3.ListResultMsg:
		return m.s3.UpdateBrowser(m, msg), true
	case svcs3.WriteResultMsg:
		return m.s3.UpdateBrowser(m, msg), true
	case svcs3.ExportResultMsg:
		return m.s3.UpdateBrowser(m, msg), true
	case svcs3.PresignResultMsg:
		return m.s3.UpdateBrowser(m, msg), true
	case svcs3.ObjectResultMsg:
		return m.s3.UpdateObject(m, msg), true
	case svcs3.HeadResultMsg:
		return m.s3.UpdateObject(m, msg), true
	case s3EditorClosedMsg:
		return m.handleS3EditorClosed(msg), true
	}
	return nil, false
}
