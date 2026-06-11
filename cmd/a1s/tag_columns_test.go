package main

// Tag columns end-to-end: the column picker's `t` form through real key
// dispatch, persistence into the views: config, and tag-cell rendering. The
// parsing/row-building unit coverage lives in internal/props and
// internal/app/browse.

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// typeChars drives printable runes through Update one keypress at a time.
func typeChars(m model, text string) model {
	for _, r := range text {
		m = step(m, keyPress(r, string(r)))
	}
	return m
}

// TestColumnPickerTagForm_EndToEnd: c opens the picker, t opens the tag form,
// typing a key and pressing enter adds the selected tag column, and the
// picker's enter-save persists it into the active type's view definition.
func TestColumnPickerTagForm_EndToEnd(t *testing.T) {
	m := browsingWithRows(t)

	m = step(m, hotkey('c'))
	if m.overlay != overlayColumns {
		t.Fatalf("overlay = %v, want overlayColumns", m.overlay)
	}
	m = step(m, hotkey('t'))
	if !m.browse.Columns.TagEntry {
		t.Fatal("t should open the tag form")
	}

	// While the form is focused, global single-char keys are text entry: '?'
	// must not toggle full help.
	if m.help.ShowAll {
		t.Fatal("precondition: full help off")
	}
	m = step(m, keyPress('?', "?"))
	if m.help.ShowAll {
		t.Fatal("'?' while typing a tag key toggled help")
	}
	if got := m.browse.Columns.TagForm.Value("key"); got != "?" {
		t.Fatalf("form value = %q, want the typed '?'", got)
	}

	// Clear the '?' and type the real key.
	m = step(m, keyName(tea.KeyBackspace))
	m = typeChars(m, "Env")
	m = step(m, keyName(tea.KeyEnter))
	if m.browse.Columns.TagEntry {
		t.Fatal("enter should close the tag form")
	}
	if got := m.browse.Columns.SelectedNames(); !reflect.DeepEqual(got, []string{"Arn", "tag:Env"}) {
		t.Fatalf("picker selection = %v, want [Arn tag:Env]", got)
	}

	// Save the working copy: live columns and persisted view both update.
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay != overlayNone {
		t.Fatalf("save should close the picker, overlay = %v", m.overlay)
	}
	if got := m.browse.List.Cols; !reflect.DeepEqual(got, []string{"Arn", "tag:Env"}) {
		t.Fatalf("live cols = %v, want [Arn tag:Env]", got)
	}
	if got := m.cfg.View(m.aws.typeName).Columns; !reflect.DeepEqual(got, []string{"Arn", "tag:Env"}) {
		t.Fatalf("persisted view columns = %v, want [Arn tag:Env]", got)
	}
}

// TestColumnPickerTagForm_EscLeavesPicker: esc in the form returns to the
// picker (overlay stays open, selection untouched); a second esc discards.
func TestColumnPickerTagForm_EscLeavesPicker(t *testing.T) {
	m := browsingWithRows(t)
	m = drive(m, hotkey('c'), hotkey('t'))
	m = typeChars(m, "Team")
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayColumns || m.browse.Columns.TagEntry {
		t.Fatalf("esc should close only the form: overlay=%v tagEntry=%v", m.overlay, m.browse.Columns.TagEntry)
	}
	if got := m.browse.Columns.SelectedNames(); !reflect.DeepEqual(got, []string{"Arn"}) {
		t.Fatalf("selection after cancel = %v, want [Arn]", got)
	}
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatalf("second esc should discard the picker, overlay = %v", m.overlay)
	}
}

// TestColumnPickerRendersAsModalOverList: the picker is a centered modal —
// the resource list (its rows and body title) stays visible behind the
// picker's framed table.
func TestColumnPickerRendersAsModalOverList(t *testing.T) {
	m := browsingWithRows(t)
	m = step(m, hotkey('c'))
	if m.overlay != overlayColumns {
		t.Fatalf("overlay = %v, want overlayColumns", m.overlay)
	}
	f := frame(m)
	for _, want := range []string{
		"Columns",     // the modal frame title
		"COLUMN",      // the picker table header inside the modal
		"bucket-",     // a list row visible behind the modal
		"instance(",   // the resource-list body title stays on the border
		"Marked rows", // the picker hint inside the modal
	} {
		if !strings.Contains(f, want) {
			t.Fatalf("frame missing %q:\n%s", want, f)
		}
	}
}

// TestListRendersTagColumnFromPage: rows with Tags in the ListResources
// Properties render the tag value cell in both CloudFormation shapes; a row
// without the tag stays sparse.
func TestListRendersTagColumnFromPage(t *testing.T) {
	m := browsing(t)
	m.browse.List.Cols = []string{"tag:Team"}
	m.propagateSize()
	m.browse.List.Reset()
	ids := []string{"r-list", "r-map", "r-bare"}
	props := []string{
		`{"Name":"r-list","Tags":[{"Key":"Team","Value":"core"}]}`,
		`{"Name":"r-map","Tags":{"Team":"infra"}}`,
		`{"Name":"r-bare"}`,
	}
	m = step(m, pageMsg(m, ids, props))

	rows := m.browse.List.Tbl.Rows()
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	want := map[string]string{"r-list": "core", "r-map": "infra", "r-bare": ""}
	for _, row := range rows {
		if row[1] != want[row[0]] {
			t.Fatalf("row %s tag cell = %q, want %q", row[0], row[1], want[row[0]])
		}
	}
}
