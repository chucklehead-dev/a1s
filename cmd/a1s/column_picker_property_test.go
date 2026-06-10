package main

// Stateful hegel tests for the column picker itself. The resource-list machine
// already visits the picker as one part of the primary browser flow; this
// narrower machine keeps reopening, mutating, saving, and cancelling the picker
// so it spends most of its generated steps in the column workflow.

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"hegel.dev/go/hegel"
)

type columnPickerMachine struct {
	m      *model
	schema []string
}

func newColumnPickerMachine(t *testing.T) *columnPickerMachine {
	t.Helper()
	rm := newResourceListMachine(t)
	rm.step(rm.currentPageMsg(3))

	m := rm.m
	m.overlay = overlayColumns
	_ = m.columnPicker.open(resourceListColumns, m.resourceList.cols)
	m.propagateSize()
	return &columnPickerMachine{m: m, schema: slices.Clone(resourceListColumns)}
}

func (cm *columnPickerMachine) step(msg tea.Msg) {
	next, _ := cm.m.Update(msg)
	m := next.(model)
	cm.m = &m
}

func columnChoiceNames(choices []columnChoice) []string {
	names := make([]string, 0, len(choices))
	for _, choice := range choices {
		names = append(names, choice.name)
	}
	return names
}

func availableColumnChoiceNames(choices []columnChoice) []string {
	names := make([]string, 0, len(choices))
	for _, choice := range choices {
		if choice.required || choice.selected {
			continue
		}
		names = append(names, choice.name)
	}
	return names
}

func assertNoDuplicateColumns(tc hegel.TestCase, label string, names []string) {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if seen[name] {
			tc.Errorf("%s contains duplicate column %q: %v", label, name, names)
			tc.FailNow()
		}
		seen[name] = true
	}
}

func (cm *columnPickerMachine) RuleResize(tc hegel.TestCase) {
	w := hegel.Draw(tc, hegel.Integers(1, 140))
	h := hegel.Draw(tc, hegel.Integers(1, 50))
	cm.step(tea.WindowSizeMsg{Width: w, Height: h})
}

func (cm *columnPickerMachine) RuleReopen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayNone && cm.m.state == screenResourceList)
	cm.step(keyPress('c', "c"))
}

func (cm *columnPickerMachine) RuleMoveCursor(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	key := hegel.Draw(tc, hegel.SampledFrom([]tea.KeyPressMsg{
		keyName(tea.KeyUp),
		keyName(tea.KeyDown),
	}))
	cm.step(key)
}

func (cm *columnPickerMachine) RuleAddHighlightedColumn(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	idxs := columnChoiceIndexes(cm.m.columnPicker.choices, func(choice columnChoice) bool {
		return !choice.required && !choice.selected
	})
	tc.Assume(len(idxs) > 0)
	cm.m.columnPicker.tbl.SetCursor(hegel.Draw(tc, hegel.SampledFrom(idxs)))
	cm.step(keyPress(tea.KeySpace, " "))
}

func (cm *columnPickerMachine) RuleRemoveHighlightedColumn(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	idxs := columnChoiceIndexes(cm.m.columnPicker.choices, func(choice columnChoice) bool {
		return !choice.required && choice.selected
	})
	tc.Assume(len(idxs) > 0)
	cm.m.columnPicker.tbl.SetCursor(hegel.Draw(tc, hegel.SampledFrom(idxs)))
	cm.step(keyName(tea.KeyDelete))
}

func (cm *columnPickerMachine) RuleMoveSelectedColumn(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	idxs := columnChoiceIndexes(cm.m.columnPicker.choices, func(choice columnChoice) bool {
		return !choice.required
	})
	tc.Assume(len(idxs) > 1)
	cm.m.columnPicker.tbl.SetCursor(hegel.Draw(tc, hegel.SampledFrom(idxs)))
	key := hegel.Draw(tc, hegel.SampledFrom([]tea.KeyPressMsg{
		keyPress('J', "J"),
		keyPress('K', "K"),
	}))
	cm.step(key)
}

func (cm *columnPickerMachine) RuleMarkRange(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	tc.Assume(len(cm.m.columnPicker.choices) > 1)
	idx := hegel.Draw(tc, hegel.Integers(1, len(cm.m.columnPicker.choices)-1))
	cm.m.columnPicker.tbl.SetCursor(idx)
	cm.step(tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})
}

func (cm *columnPickerMachine) RuleClearMarks(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	cm.step(tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl})
}

func (cm *columnPickerMachine) RuleSaveAndReopen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	want := cm.m.columnPicker.selectedNames()
	cm.step(keyName(tea.KeyEnter))
	if cm.m.overlay != overlayNone {
		tc.Errorf("save left overlay = %v, want overlayNone", cm.m.overlay)
		tc.FailNow()
	}
	if !slices.Equal(cm.m.resourceList.cols, want) {
		tc.Errorf("save cols = %v, want selected %v", cm.m.resourceList.cols, want)
		tc.FailNow()
	}
	if !slices.Equal(cm.m.cfg.Columns[cm.m.aws.typeName], want) {
		tc.Errorf("persisted cols = %v, want %v", cm.m.cfg.Columns[cm.m.aws.typeName], want)
		tc.FailNow()
	}
	cm.step(keyPress('c', "c"))
}

func (cm *columnPickerMachine) RuleCancelAndReopen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	before := slices.Clone(cm.m.resourceList.cols)
	cm.step(keyName(tea.KeyEscape))
	if !slices.Equal(cm.m.resourceList.cols, before) {
		tc.Errorf("cancel changed resourceList.cols: %v -> %v", before, cm.m.resourceList.cols)
		tc.FailNow()
	}
	cm.step(keyPress('c', "c"))
}

func (cm *columnPickerMachine) RuleApplyMatchingSchema(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	columns := hegel.Draw(tc, hegel.SampledFrom([][]string{
		cm.schema,
		{"PolicyArn", "AttachmentCount", "PermissionsBoundaryUsageCount"},
		{"DefaultVersionId", "Path", "Tags"},
		nil,
	}))
	cm.step(schemaLoadedMsg{
		TypeName: cm.m.aws.typeName,
		ScopeKey: cm.m.browseScopeKey(),
		Columns:  slices.Clone(columns),
	})
}

func (cm *columnPickerMachine) RuleDropStaleSchema(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	before := availableColumnChoiceNames(cm.m.columnPicker.choices)
	cm.step(schemaLoadedMsg{
		TypeName: "AWS::S3::Bucket",
		ScopeKey: cm.m.browseScopeKey(),
		Columns:  []string{"BucketName", "Tags"},
	})
	after := availableColumnChoiceNames(cm.m.columnPicker.choices)
	if !slices.Equal(after, before) {
		tc.Errorf("stale schema changed available columns: %v -> %v", before, after)
		tc.FailNow()
	}
}

func (cm *columnPickerMachine) RuleAppendPageWhileOpen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	rm := &resourceListMachine{m: cm.m, nextID: len(cm.m.resourceList.ids)}
	rm.step(rm.currentPageMsg(hegel.Draw(tc, hegel.Integers(0, 3))))
	cm.m = rm.m
}

func (cm *columnPickerMachine) InvariantRenderTotal(tc hegel.TestCase) {
	defer func() {
		if r := recover(); r != nil {
			tc.Errorf("View panicked: %v", r)
			tc.FailNow()
		}
	}()
	_ = cm.m.View().Content
}

func (cm *columnPickerMachine) InvariantColumnPickerPartition(tc hegel.TestCase) {
	if cm.m.overlay != overlayColumns {
		return
	}
	selected := cm.m.columnPicker.selectedNames()
	available := availableColumnChoiceNames(cm.m.columnPicker.choices)
	assertNoDuplicateColumns(tc, "selected", selected)
	assertNoDuplicateColumns(tc, "available", available)
	assertNoDuplicateColumns(tc, "choices", columnChoiceNames(cm.m.columnPicker.choices))
	selectedSet := make(map[string]bool, len(selected))
	for _, name := range selected {
		selectedSet[name] = true
	}
	for _, name := range available {
		if selectedSet[name] {
			tc.Errorf("column %q appears in both selected and available", name)
			tc.FailNow()
		}
	}
}

func columnChoiceIndexes(choices []columnChoice, accept func(columnChoice) bool) []int {
	out := make([]int, 0, len(choices))
	for i, choice := range choices {
		if accept(choice) {
			out = append(out, i)
		}
	}
	return out
}

func (cm *columnPickerMachine) InvariantResourceListTableShape(tc hegel.TestCase) {
	s := &cm.m.resourceList
	if len(s.rows) != len(s.ids) {
		tc.Errorf("rows len = %d, ids len = %d", len(s.rows), len(s.ids))
		tc.FailNow()
	}
	wantCells := len(s.cols) + 1
	for i, row := range s.rows {
		if len(row) != wantCells {
			tc.Errorf("row %d cells = %d, want %d (cols=%v row=%v)", i, len(row), wantCells, s.cols, row)
			tc.FailNow()
		}
	}
	wantTableCells := len(s.columns())
	if gotCols := len(s.tbl.Columns()); gotCols != wantTableCells {
		tc.Errorf("table columns = %d, want visible %d (resource cols=%v)", gotCols, wantTableCells, s.cols)
		tc.FailNow()
	}
	for i, row := range s.tbl.Rows() {
		if len(row) != wantTableCells {
			tc.Errorf("visible row %d cells = %d, want %d (row=%v)", i, len(row), wantTableCells, row)
			tc.FailNow()
		}
	}
}

func TestColumnPicker_Stateful(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		hegel.RunStateful(ht, newColumnPickerMachine(ht.T))
	}, hegel.WithTestCases(25))
}
