package main

// Stateful hegel tests for the column picker itself. The resource-list machine
// already visits the picker as one part of the primary browser flow; this
// narrower machine keeps reopening, mutating, saving, and cancelling the picker
// so it spends most of its generated steps in the column workflow.

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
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
	_ = m.browse.Columns.Open(resourceListColumns, m.browse.List.Cols)
	m.propagateSize()
	return &columnPickerMachine{m: m, schema: slices.Clone(resourceListColumns)}
}

func (cm *columnPickerMachine) step(msg tea.Msg) {
	next, _ := cm.m.Update(msg)
	m := next.(model)
	cm.m = &m
}

func columnChoiceNames(choices []browse.Choice) []string {
	names := make([]string, 0, len(choices))
	for _, choice := range choices {
		names = append(names, choice.Name)
	}
	return names
}

func availableColumnChoiceNames(choices []browse.Choice) []string {
	names := make([]string, 0, len(choices))
	for _, choice := range choices {
		if choice.Required || choice.Selected {
			continue
		}
		names = append(names, choice.Name)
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
	idxs := columnChoiceIndexes(cm.m.browse.Columns.Choices, func(choice browse.Choice) bool {
		return !choice.Required && !choice.Selected
	})
	tc.Assume(len(idxs) > 0)
	cm.m.browse.Columns.Tbl.SetCursor(hegel.Draw(tc, hegel.SampledFrom(idxs)))
	cm.step(keyPress(tea.KeySpace, " "))
}

func (cm *columnPickerMachine) RuleRemoveHighlightedColumn(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	idxs := columnChoiceIndexes(cm.m.browse.Columns.Choices, func(choice browse.Choice) bool {
		return !choice.Required && choice.Selected
	})
	tc.Assume(len(idxs) > 0)
	cm.m.browse.Columns.Tbl.SetCursor(hegel.Draw(tc, hegel.SampledFrom(idxs)))
	cm.step(keyName(tea.KeyDelete))
}

func (cm *columnPickerMachine) RuleMoveSelectedColumn(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	idxs := columnChoiceIndexes(cm.m.browse.Columns.Choices, func(choice browse.Choice) bool {
		return !choice.Required
	})
	tc.Assume(len(idxs) > 1)
	cm.m.browse.Columns.Tbl.SetCursor(hegel.Draw(tc, hegel.SampledFrom(idxs)))
	key := hegel.Draw(tc, hegel.SampledFrom([]tea.KeyPressMsg{
		keyPress('J', "J"),
		keyPress('K', "K"),
	}))
	cm.step(key)
}

func (cm *columnPickerMachine) RuleMarkRange(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	tc.Assume(len(cm.m.browse.Columns.Choices) > 1)
	idx := hegel.Draw(tc, hegel.Integers(1, len(cm.m.browse.Columns.Choices)-1))
	cm.m.browse.Columns.Tbl.SetCursor(idx)
	cm.step(tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})
}

func (cm *columnPickerMachine) RuleClearMarks(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	cm.step(tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl})
}

func (cm *columnPickerMachine) RuleSaveAndReopen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	want := cm.m.browse.Columns.SelectedNames()
	cm.step(keyName(tea.KeyEnter))
	if cm.m.overlay != overlayNone {
		tc.Errorf("save left overlay = %v, want overlayNone", cm.m.overlay)
		tc.FailNow()
	}
	if !slices.Equal(cm.m.browse.List.Cols, want) {
		tc.Errorf("save cols = %v, want selected %v", cm.m.browse.List.Cols, want)
		tc.FailNow()
	}
	if !slices.Equal(cm.m.cfg.View(cm.m.aws.typeName).Columns, want) {
		tc.Errorf("persisted cols = %v, want %v", cm.m.cfg.View(cm.m.aws.typeName).Columns, want)
		tc.FailNow()
	}
	cm.step(keyPress('c', "c"))
}

func (cm *columnPickerMachine) RuleCancelAndReopen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	before := slices.Clone(cm.m.browse.List.Cols)
	cm.step(keyName(tea.KeyEscape))
	if !slices.Equal(cm.m.browse.List.Cols, before) {
		tc.Errorf("cancel changed resourceList.cols: %v -> %v", before, cm.m.browse.List.Cols)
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
	cm.step(browse.SchemaColumnsMsg{
		TypeName: cm.m.aws.typeName,
		ScopeKey: cm.m.browseScopeKey(),
		Columns:  slices.Clone(columns),
	})
}

func (cm *columnPickerMachine) RuleDropStaleSchema(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	before := availableColumnChoiceNames(cm.m.browse.Columns.Choices)
	cm.step(browse.SchemaColumnsMsg{
		TypeName: "AWS::S3::Bucket",
		ScopeKey: cm.m.browseScopeKey(),
		Columns:  []string{"BucketName", "Tags"},
	})
	after := availableColumnChoiceNames(cm.m.browse.Columns.Choices)
	if !slices.Equal(after, before) {
		tc.Errorf("stale schema changed available columns: %v -> %v", before, after)
		tc.FailNow()
	}
}

func (cm *columnPickerMachine) RuleAppendPageWhileOpen(tc hegel.TestCase) {
	tc.Assume(cm.m.overlay == overlayColumns)
	rm := &resourceListMachine{m: cm.m, nextID: len(cm.m.browse.List.IDs)}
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
	selected := cm.m.browse.Columns.SelectedNames()
	available := availableColumnChoiceNames(cm.m.browse.Columns.Choices)
	assertNoDuplicateColumns(tc, "selected", selected)
	assertNoDuplicateColumns(tc, "available", available)
	assertNoDuplicateColumns(tc, "choices", columnChoiceNames(cm.m.browse.Columns.Choices))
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

func columnChoiceIndexes(choices []browse.Choice, accept func(browse.Choice) bool) []int {
	out := make([]int, 0, len(choices))
	for i, choice := range choices {
		if accept(choice) {
			out = append(out, i)
		}
	}
	return out
}

func (cm *columnPickerMachine) InvariantResourceListTableShape(tc hegel.TestCase) {
	s := &cm.m.browse.List
	if len(s.Rows) != len(s.IDs) {
		tc.Errorf("Rows len = %d, IDs len = %d", len(s.Rows), len(s.IDs))
		tc.FailNow()
	}
	wantCells := len(s.Cols) + 1
	for i, row := range s.Rows {
		if len(row) != wantCells {
			tc.Errorf("row %d cells = %d, want %d (Cols=%v row=%v)", i, len(row), wantCells, s.Cols, row)
			tc.FailNow()
		}
	}
	wantTableCells := len(s.VisibleColumns())
	if gotCols := len(s.Tbl.Columns()); gotCols != wantTableCells {
		tc.Errorf("table columns = %d, want visible %d (resource cols=%v)", gotCols, wantTableCells, s.Cols)
		tc.FailNow()
	}
	for i, row := range s.Tbl.Rows() {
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
