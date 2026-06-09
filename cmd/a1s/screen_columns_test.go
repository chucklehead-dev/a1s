package main

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// openPicker builds a model with the column picker open over the resource list.
// The picker holds a single ordered working copy: marked rows are selected
// columns, unmarked rows are available columns, and the implicit Identifier row
// is required but excluded from selectedNames().
func openPicker(t *testing.T, available, current []string) model {
	t.Helper()
	m := newTestModel(t)
	m = withSession(m)
	m.state = screenResourceList
	m.overlay = overlayColumns
	m.columnPicker.open(available, current)
	m.propagateSize()
	return m
}

// keyPress builds a KeyPressMsg the way the runtime delivers one: a key code
// plus its text. Mirrors how the terminal driver populates the event so
// msg.String() matches production ("space", "J", "delete", …).
func keyPress(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

func keyName(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

// TestColumnPicker_SpaceMarks drives a real space keypress and asserts the
// highlighted row becomes part of the selected working copy. This guards the
// key-string match (ultraviolet stringifies space as "space", not " ").
func TestColumnPicker_SpaceMarks(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State", "InstanceType"}, []string{"Arn"})
	selectChoice(t, &m, "State")

	m = step(m, keyPress(tea.KeySpace, " "))

	if got := m.columnPicker.selectedNames(); !reflect.DeepEqual(got, []string{"Arn", "State"}) {
		t.Errorf("after space-mark, selected = %v, want [Arn State]", got)
	}
	if got := availNames(m); !reflect.DeepEqual(got, []string{"InstanceType"}) {
		t.Errorf("available = %v, want [InstanceType]", got)
	}
}

func TestColumnPicker_ImplicitIdentifierNotSaved(t *testing.T) {
	m := openPicker(t, []string{"Arn"}, []string{"Arn"})
	if got := choiceNames(m); len(got) == 0 || got[0] != implicitIdentifierColumn {
		t.Fatalf("first choice = %v, want implicit Identifier first", got)
	}
	if got := m.columnPicker.selectedNames(); !reflect.DeepEqual(got, []string{"Arn"}) {
		t.Fatalf("selectedNames = %v, want [Arn]", got)
	}
}

// TestColumnPicker_DeleteUnmarks drives a delete keypress on a marked row.
func TestColumnPicker_DeleteUnmarks(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State"}, []string{"Arn", "State"})
	selectChoice(t, &m, "Arn")

	m = step(m, keyName(tea.KeyDelete))

	if got := m.columnPicker.selectedNames(); !reflect.DeepEqual(got, []string{"State"}) {
		t.Errorf("after delete, selected = %v, want [State]", got)
	}
}

// TestColumnPicker_ReorderJK moves a selected column down with capital J.
func TestColumnPicker_ReorderJK(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State", "InstanceType"}, []string{"Arn", "State", "InstanceType"})
	selectChoice(t, &m, "Arn")

	m = step(m, keyPress('J', "J")) // move Arn down one

	if got := m.columnPicker.selectedNames(); !reflect.DeepEqual(got, []string{"State", "Arn", "InstanceType"}) {
		t.Errorf("after J move, selected = %v, want [State Arn InstanceType]", got)
	}
}

func TestColumnPicker_CtrlSpaceMarksRange(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State", "InstanceType"}, []string{"Arn"})
	selectChoice(t, &m, "InstanceType")

	m = step(m, tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})

	if got := m.columnPicker.selectedNames(); !reflect.DeepEqual(got, []string{"Arn", "State", "InstanceType"}) {
		t.Errorf("after ctrl+space range mark, selected = %v, want [Arn State InstanceType]", got)
	}
}

func TestColumnPicker_ClearMarksKeepsIdentifierRequired(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State"}, []string{"Arn", "State"})

	m = step(m, tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl})

	if got := m.columnPicker.selectedNames(); len(got) != 0 {
		t.Errorf("after clear marks, selectedNames = %v, want empty", got)
	}
	if !m.columnPicker.choices[0].required || !m.columnPicker.choices[0].selected {
		t.Error("clear marks should keep the implicit Identifier row required and marked")
	}
}

// TestColumnPicker_EnterSavesEscDiscards verifies enter applies the working copy
// (persisting + updating list cols) while esc leaves cols untouched.
func TestColumnPicker_EnterSaves(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State"}, []string{"Arn"})
	m.resourceList.cols = []string{"Arn"}
	selectChoice(t, &m, "State")
	m = step(m, keyPress(tea.KeySpace, " "))
	m = step(m, keyName(tea.KeyEnter))

	if got := m.resourceList.cols; !reflect.DeepEqual(got, []string{"Arn", "State"}) {
		t.Errorf("after enter-save, resourceList.cols = %v, want [Arn State]", got)
	}
	if m.overlay != overlayNone {
		t.Errorf("enter should close the overlay, overlay = %v", m.overlay)
	}
	if got := m.cfg.Columns[m.aws.typeName]; !reflect.DeepEqual(got, []string{"Arn", "State"}) {
		t.Errorf("enter should persist columns, cfg = %v, want [Arn State]", got)
	}
}

func TestApplyColumnsForGroupForcesMetadataButPersistsProperties(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.browseRegionScopeID = ""
	m.activeRegionScope = nil
	m.activeGroupScopeID = "both"
	m.resourceList.cols = withResourceMetadataColumns([]string{"Arn"})

	_ = m.applyColumns([]string{"Arn"})

	if got := m.resourceList.cols; !reflect.DeepEqual(got, []string{resourceColumnAccountID, resourceColumnRegion, "Arn"}) {
		t.Fatalf("live columns = %v, want [AccountID Region Arn]", got)
	}
	if got := m.cfg.Columns[m.aws.typeName]; !reflect.DeepEqual(got, []string{"Arn"}) {
		t.Fatalf("saved columns = %v, want [Arn]", got)
	}
}

func TestColumnPicker_SaveAfterRemovingColumnDoesNotPanic(t *testing.T) {
	current := []string{"PolicyArn", "DefaultVersionId", "AttachmentCount", "IsAttachable"}
	m := newTestModel(t)
	m = withSession(m)
	m.state = screenResourceList
	m.gen = 1
	m.fetch.Reset(1, newFakeGetter(), m.browseScopeKey(), m.aws.typeName)
	m.resourceList.cols = current
	m.propagateSize()
	m = step(m, resourcesPageMsg{
		gen:      m.gen,
		typeName: m.aws.typeName,
		scopeKey: m.browseScopeKey(),
		ids:      []string{"policy-1"},
		props: []string{`{
			"PolicyArn":"arn:aws:iam::aws:policy/policy-1",
			"DefaultVersionId":"v1",
			"AttachmentCount":1,
			"IsAttachable":true
		}`},
	})

	m.overlay = overlayColumns
	m.columnPicker.open(current, current)
	selectChoice(t, &m, "IsAttachable")
	m = step(m, keyName(tea.KeyDelete))

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("saving after removing a selected column panicked: %v", r)
		}
	}()
	m = step(m, keyName(tea.KeyEnter))

	want := current[:len(current)-1]
	if got := m.resourceList.cols; !reflect.DeepEqual(got, want) {
		t.Errorf("resourceList.cols = %v, want %v", got, want)
	}
	if m.overlay != overlayNone {
		t.Errorf("enter should close the overlay, overlay = %v", m.overlay)
	}
	if got := m.resourceList.selectedID(); got != "policy-1" {
		t.Errorf("selectedID after save = %q, want policy-1", got)
	}
}

func TestColumnPicker_EscDiscards(t *testing.T) {
	m := openPicker(t, []string{"Arn", "State"}, []string{"Arn"})
	m.resourceList.cols = []string{"Arn"}
	selectChoice(t, &m, "State")
	m = step(m, keyPress(tea.KeySpace, " ")) // mark State in working copy
	m = step(m, keyName(tea.KeyEscape))

	if got := m.resourceList.cols; !reflect.DeepEqual(got, []string{"Arn"}) {
		t.Errorf("after esc-discard, resourceList.cols = %v, want unchanged [Arn]", got)
	}
	if m.overlay != overlayNone {
		t.Errorf("esc should close the overlay, overlay = %v", m.overlay)
	}
}

// TestColumnPicker_OpensViaHotkey drives the 'c' key through handleGlobalKeys to
// confirm the binding actually opens the overlay from the resource list.
func TestColumnPicker_OpensViaHotkey(t *testing.T) {
	m := openPickerlessList(t)
	cmd, handled := m.handleGlobalKeys(keyPress('c', "c"))
	_ = cmd
	if !handled {
		t.Fatal("'c' was not handled from the resource list")
	}
	if m.overlay != overlayColumns {
		t.Errorf("'c' did not open the column picker, overlay = %v", m.overlay)
	}
	if got := availNames(m); !reflect.DeepEqual(got, []string{resourceColumnAccountID, resourceColumnRegion}) {
		t.Errorf("Available = %v, want origin metadata columns", got)
	}
}

// availNames returns the unmarked, non-required column names in row order.
func availNames(m model) []string {
	names := make([]string, 0, len(m.columnPicker.choices))
	for _, choice := range m.columnPicker.choices {
		if choice.required || choice.selected {
			continue
		}
		names = append(names, choice.name)
	}
	return names
}

func choiceNames(m model) []string {
	names := make([]string, 0, len(m.columnPicker.choices))
	for _, choice := range m.columnPicker.choices {
		names = append(names, choice.name)
	}
	return names
}

func selectChoice(t *testing.T, m *model, name string) {
	t.Helper()
	for i, choice := range m.columnPicker.choices {
		if choice.name == name {
			m.columnPicker.tbl.SetCursor(i)
			m.columnPicker.rebuildRows()
			return
		}
	}
	t.Fatalf("choice %q not found in %v", name, choiceNames(*m))
}

// TestColumnPicker_DropsStaleSchema verifies a schema that arrives for a
// different (scope, type) than the picker is open on is ignored. Without the
// guard, a late describe from a previously-selected type repaints the Available
// pane with the wrong type's columns (the schema fetch bypasses the fetcher's
// generation guard, so it needs its own scopeKey/typeName check).
func TestColumnPicker_DropsStaleSchema(t *testing.T) {
	// Picker is open on the withSession scope/type (AWS::EC2::Instance).
	m := openPicker(t, []string{"Arn", "State"}, []string{"Arn"})
	before := availNames(m) // [State]

	// A schema for a DIFFERENT type lands late (user switched types meanwhile).
	m = step(m, schemaLoadedMsg{
		typeName: "AWS::S3::Bucket",
		scopeKey: m.browseScopeKey(),
		columns:  []string{"BucketName", "Tags"},
	})

	if got := availNames(m); !reflect.DeepEqual(got, before) {
		t.Errorf("stale schema changed available rows: got %v, want unchanged %v", got, before)
	}
}

// TestColumnPicker_AppliesMatchingSchema is the positive case: a schema for the
// current (scope, type) repopulates available rows while preserving marks.
func TestColumnPicker_AppliesMatchingSchema(t *testing.T) {
	m := openPicker(t, []string{"Arn"}, []string{"Arn"}) // Available starts empty (Arn selected)

	m = step(m, schemaLoadedMsg{
		typeName: m.aws.typeName,
		scopeKey: m.browseScopeKey(),
		columns:  []string{"Arn", "State", "InstanceType"},
	})

	if got := availNames(m); !reflect.DeepEqual(got, []string{resourceColumnAccountID, resourceColumnRegion, "State", "InstanceType"}) {
		t.Errorf("matching schema: Available = %v, want [AccountID Region State InstanceType]", got)
	}
}

// openPickerlessList builds a resource-list model (no overlay) with a fetcher
// reset, so handleGlobalKeys can open the picker.
func openPickerlessList(t *testing.T) model {
	t.Helper()
	m := newTestModel(t)
	m = withSession(m)
	m.state = screenResourceList
	m.gen = 1
	m.fetch.Reset(1, newFakeGetter(), m.browseScopeKey(), m.aws.typeName)
	m.resourceList.cols = []string{"Arn"}
	m.propagateSize()
	return m
}
