package main

// Shared produce-from-file picker (feature (e)): `U` on the SQS results,
// Kinesis stream pane, and DynamoDB results opens a file-mode filepicker;
// the picked file's bytes feed the surface's sender/producer/writer. This
// generalizes the S3 upload picker pattern (model_s3_write.go,
// overlayS3FilePicker) into one overlay routed back to its origin surface by
// a target tag, so the three new surfaces share a single picker rather than
// each carving their own. The S3 upload picker predates this and keeps its
// own overlay (its result begins a key prompt, not a direct send).
//
// Produce-from-file is a MUTATION: each entry point applies the same
// read-only gate its $EDITOR produce sibling applies BEFORE opening the
// picker. A missing/unreadable/oversize file surfaces as a status line — it
// never reopens an editor (there is no editor in this arm).

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/filepicker"
)

// filePickerTarget identifies which surface opened the shared picker so the
// selection routes back to the right sender/producer/writer.
type filePickerTarget int

const (
	filePickerNone filePickerTarget = iota
	filePickerSQS
	filePickerKinesis
	filePickerDynamo
)

// filePickerFlow holds the open shared picker and its target. nil picker = no
// picker open. Cleared on selection or cancel. prior is the overlay the picker
// was opened over (SQS poll / DynamoDB viewer are themselves overlays): the
// picker restores it on close rather than dropping to the bare browser. The
// Kinesis pane is a screen-level overlay too; restoring its enum keeps the
// pane visible while the produce result lands.
type filePickerFlow struct {
	picker *filepicker.Model
	target filePickerTarget
	prior  overlayKind
}

// openFilePicker opens the file-mode picker for target. Callers gate read-only
// BEFORE calling (produce-from-file is a mutation). The current overlay is
// remembered so the picker can restore it on close.
func (m *model) openFilePicker(target filePickerTarget) tea.Cmd {
	fp := filepicker.New("", filepicker.ModeFile)
	m.filePicker.picker = &fp
	m.filePicker.target = target
	m.filePicker.prior = m.overlay
	m.setOverlay(overlayFilePicker)
	m.propagateSize()
	return fp.Init()
}

// closeFilePicker tears the picker down and restores the overlay it was opened
// over (without clearing the peek chain — these surfaces have none open).
func (m *model) closeFilePicker() {
	prior := m.filePicker.prior
	m.filePicker.picker = nil
	m.filePicker.target = filePickerNone
	m.filePicker.prior = overlayNone
	m.setOverlay(prior)
}

// updateFilePicker drives the open picker; on a selection it routes the path to
// the target's produce-from-file handler, on cancel it closes the overlay.
func (m *model) updateFilePicker(msg tea.Msg) tea.Cmd {
	if m.filePicker.picker == nil {
		return nil
	}
	cmd := m.filePicker.picker.Update(msg)
	res := m.filePicker.picker.Result()
	if !res.Done {
		return cmd
	}
	path := res.Path
	cancelled := res.Cancelled
	target := m.filePicker.target
	m.closeFilePicker()
	if cancelled || path == "" {
		m.status = "produce-from-file cancelled"
		return nil
	}
	switch target {
	case filePickerSQS:
		return m.produceSQSFromFile(path)
	case filePickerKinesis:
		return m.produceKinesisFromFile(path)
	case filePickerDynamo:
		return m.produceDynamoFromFile(path)
	}
	return nil
}

// filePickerAdapter binds the shared produce-from-file picker overlay onto the
// registry's screenController contract.
type filePickerAdapter struct{ m *model }

var _ screenController = filePickerAdapter{}

func (a filePickerAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.updateFilePicker(msg)
}

func (a filePickerAdapter) view(m *model) string {
	if m.filePicker.picker == nil {
		return ""
	}
	return m.filePicker.picker.View()
}

func (a filePickerAdapter) setSize(w, h int) {
	if a.m.filePicker.picker != nil {
		a.m.filePicker.picker.SetSize(w, h)
	}
}

func (a filePickerAdapter) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Back}
}
