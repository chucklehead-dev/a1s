package main

// Root-model dispatch tests for the bulk tag editor: the `T` hotkey's gates
// (list-only, read-only, no-target no-op), the two-stage flow through the
// form and the shared confirm overlay, and the cancel paths. The form's own
// state machine is covered in internal/app/mutate; goldens live in
// view_test.go.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/mutate"
)

// taggingTwoMarkedRows parks a browsing model with rows 0 and 2 marked.
func taggingTwoMarkedRows(t *testing.T) model {
	t.Helper()
	m := browsingWithRows(t)
	m = drive(m, spaceKey())
	m.browse.List.Tbl.SetCursor(2)
	m = drive(m, spaceKey())
	return m
}

func TestTagHotkeyOpensEditorOverMarkedRows(t *testing.T) {
	m := taggingTwoMarkedRows(t)

	m = drive(m, hotkey('T'))

	if m.overlay != overlayTagEditor {
		t.Fatalf("overlay = %v, want overlayTagEditor", m.overlay)
	}
	targets := m.mutate.TagEditor.Targets
	if len(targets) != 2 || targets[0].Ref.Identifier != sampleIDs[0] || targets[1].Ref.Identifier != sampleIDs[2] {
		t.Fatalf("editor targets = %+v, want marked rows in row order", targets)
	}
}

func TestTagHotkeyFallsBackToSelectedRow(t *testing.T) {
	m := browsingWithRows(t)
	m.browse.List.Tbl.SetCursor(1)

	m = drive(m, hotkey('T'))

	if m.overlay != overlayTagEditor {
		t.Fatalf("overlay = %v, want overlayTagEditor", m.overlay)
	}
	targets := m.mutate.TagEditor.Targets
	if len(targets) != 1 || targets[0].Ref.Identifier != sampleIDs[1] {
		t.Fatalf("editor targets = %+v, want the cursor row", targets)
	}
}

func TestTagHotkeyNoOpWithoutRows(t *testing.T) {
	m := browsing(t)
	m.browse.List.Reset()

	m = drive(m, hotkey('T'))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none on an empty list", m.overlay)
	}
}

func TestTagHotkeyListOnly(t *testing.T) {
	m := browsingWithRows(t)
	m.state = screenResourceDetail

	m = drive(m, hotkey('T'))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none from the detail view", m.overlay)
	}
}

// TestTagEditorFlowConfirmsAndSubmits drives the full two-stage flow. Typing
// the key text also proves text-entry suppression: "Team" contains 'e' (the
// edit hotkey), which must land in the input, not open the edit flow.
func TestTagEditorFlowConfirmsAndSubmits(t *testing.T) {
	m := taggingTwoMarkedRows(t)
	m = drive(m, hotkey('T'))

	m = typeChars(m, "Team")
	m = drive(m, keyName(tea.KeyTab))
	m = typeChars(m, "blue")
	m = drive(m, keyName(tea.KeyEnter))

	if m.overlay != overlayConfirm || m.mutate.Confirm.Kind != mutate.ConfirmTags {
		t.Fatalf("overlay/kind = %v/%v, want the tags confirmation", m.overlay, m.mutate.Confirm.Kind)
	}
	if got := m.mutate.DeleteBatch.Tag; got != (mutate.TagSpec{Key: "Team", Value: "blue"}) {
		t.Fatalf("armed spec = %+v, want set Team=blue", got)
	}
	if view := m.mutate.Confirm.View(&m); !strings.Contains(view, "2 marked resources") {
		t.Fatalf("confirm view should list the marked rows:\n%s", view)
	}

	cmd := confirmAdapter{&m}.update(&m, hotkey('y'))
	if cmd == nil {
		t.Fatal("confirm should launch the tag batch")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed after submit", m.overlay)
	}
	if !strings.Contains(m.status, "tagging 2 resource(s)") {
		t.Fatalf("status = %q, want tag batch progress", m.status)
	}
	if !m.spinnerActive {
		t.Fatal("submit should activate the spinner")
	}
}

func TestTagEditorEscCancelsForm(t *testing.T) {
	m := taggingTwoMarkedRows(t)
	m = drive(m, hotkey('T'))

	m = drive(m, keyName(tea.KeyEscape))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed on esc", m.overlay)
	}
	if m.status != "tag edit cancelled" {
		t.Fatalf("status = %q, want the cancel notice", m.status)
	}
	if m.mutate.DeleteBatch.Status != mutate.DeleteBatchNone {
		t.Fatal("no batch should be armed after a stage-one cancel")
	}
}

func TestTagConfirmEscCancelsWholeFlow(t *testing.T) {
	m := taggingTwoMarkedRows(t)
	m = drive(m, hotkey('T'))
	m = typeChars(m, "Team")
	m = drive(m, keyName(tea.KeyEnter))
	if m.overlay != overlayConfirm {
		t.Fatalf("setup: overlay = %v, want confirm", m.overlay)
	}

	m = drive(m, keyName(tea.KeyEscape))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed on esc", m.overlay)
	}
	if m.mutate.DeleteBatch.Status != mutate.DeleteBatchNone {
		t.Fatalf("batch status = %v, want reset", m.mutate.DeleteBatch.Status)
	}
	if m.status != "tag edit cancelled" {
		t.Fatalf("status = %q, want the cancel notice", m.status)
	}
}

func TestTagBatchBusyTextUsesTaggingVerb(t *testing.T) {
	m := taggingTwoMarkedRows(t)
	m = drive(m, hotkey('T'))
	m = typeChars(m, "Team")
	m = drive(m, keyName(tea.KeyEnter))
	_ = confirmAdapter{&m}.update(&m, hotkey('y'))

	if got := m.loadingStatusText(); !strings.Contains(got, "tagging 2 resource(s)") {
		t.Fatalf("activity = %q, want the tagging verb", got)
	}
}
