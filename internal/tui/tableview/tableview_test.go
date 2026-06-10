package tableview

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"charm.land/bubbles/v2/table"
)

func TestSetDataClampsCursorAndTracksSelectedKey(t *testing.T) {
	tv := New[string](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"a"}, {"b"}, {"c"}},
		[]string{"a", "b", "c"},
	)
	tv.SetCursor(2)
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}, {Title: "B", Width: 10}},
		[]table.Row{{"a", "1"}},
		[]string{"a"},
	)

	if got := tv.Cursor(); got != 0 {
		t.Fatalf("cursor = %d, want clamped 0", got)
	}
	key, ok := tv.SelectedKey()
	if !ok || key != "a" {
		t.Fatalf("selected key = %q,%v; want a,true", key, ok)
	}
	if got := len(tv.Columns()); got != 2 {
		t.Fatalf("columns = %d, want 2", got)
	}
	if got := len(tv.Rows()[0]); got != 2 {
		t.Fatalf("row cells = %d, want 2", got)
	}
}

func TestReplaceDataClampsRawTableCursor(t *testing.T) {
	tbl := table.New(table.WithFocused(true))
	ReplaceData(
		&tbl,
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"a"}, {"b"}, {"c"}},
	)
	tbl.SetCursor(2)

	ReplaceData(
		&tbl,
		[]table.Column{{Title: "A", Width: 10}, {Title: "B", Width: 10}},
		[]table.Row{{"a", "1"}},
	)

	if got := tbl.Cursor(); got != 0 {
		t.Fatalf("cursor = %d, want clamped 0", got)
	}
	if got := len(tbl.Columns()); got != 2 {
		t.Fatalf("columns = %d, want 2", got)
	}
	if got := len(tbl.Rows()[0]); got != 2 {
		t.Fatalf("row cells = %d, want 2", got)
	}
}

func TestReplaceDataAllowsEmptyRows(t *testing.T) {
	tbl := table.New(table.WithFocused(true))
	ReplaceData(&tbl, []table.Column{{Title: "A", Width: 10}}, []table.Row{{"a"}})

	ReplaceData(&tbl, []table.Column{{Title: "B", Width: 10}}, nil)

	if got := len(tbl.Rows()); got != 0 {
		t.Fatalf("rows = %d, want 0", got)
	}
	if got := tbl.Columns()[0].Title; got != "B" {
		t.Fatalf("column title = %q, want B", got)
	}
}

func TestReplaceDataEmptyResetKeepsFirstLoadedRowVisible(t *testing.T) {
	tbl := table.New(
		table.WithFocused(true),
		table.WithWidth(20),
		table.WithHeight(6),
		table.WithColumns([]table.Column{{Title: "Old", Width: 12}}),
		table.WithRows(paddedRows("old-", 30)),
	)
	tbl.MoveDown(18)

	cols := []table.Column{{Title: "New", Width: 12}}
	ReplaceData(&tbl, cols, nil)
	ReplaceData(&tbl, cols, paddedRows("new-", 5))

	if got := tbl.Cursor(); got != 0 {
		t.Fatalf("cursor = %d, want reset 0", got)
	}
	if view := tbl.View(); !strings.Contains(view, "new-00") {
		t.Fatalf("first loaded row is not visible after empty replacement:\n%s", view)
	}
}

func TestReplaceDataKeepsScrolledCursorVisible(t *testing.T) {
	rows := numberedRows("row-", 30)
	tbl := table.New(
		table.WithFocused(true),
		table.WithWidth(20),
		table.WithHeight(6),
		table.WithColumns([]table.Column{{Title: "A", Width: 12}}),
		table.WithRows(rows),
	)
	tbl.MoveDown(18)

	updated := numberedRows("updated-", 30)
	ReplaceData(&tbl, []table.Column{{Title: "A", Width: 12}}, updated)

	if got := tbl.Cursor(); got != 18 {
		t.Fatalf("cursor = %d, want preserved 18", got)
	}
	if view := tbl.View(); !strings.Contains(view, "updated-18") {
		t.Fatalf("selected row is not visible after data replacement:\n%s", view)
	}
}

func TestReplaceDataKeepsViewportForSameColumns(t *testing.T) {
	rows := paddedRows("row-", 30)
	cols := []table.Column{{Title: "A", Width: 12}}
	tbl := table.New(
		table.WithFocused(true),
		table.WithWidth(20),
		table.WithHeight(6),
		table.WithColumns(cols),
		table.WithRows(rows),
	)
	tbl.MoveDown(18)
	tbl.MoveUp(2)
	beforeView := tbl.View()
	beforeTop := firstVisibleRow(t, beforeView, "row-", len(rows))

	updated := paddedRows("updated-", 30)
	ReplaceData(&tbl, cols, updated)
	afterView := tbl.View()

	if got := tbl.Cursor(); got != 16 {
		t.Fatalf("cursor = %d, want preserved 16", got)
	}
	if afterTop := firstVisibleRow(t, afterView, "updated-", len(updated)); afterTop != beforeTop {
		t.Fatalf("top visible row = %d, want preserved %d\nbefore:\n%s\nafter:\n%s", afterTop, beforeTop, beforeView, afterView)
	}
	if !strings.Contains(afterView, "updated-16") {
		t.Fatalf("selected row is not visible after same-column replacement:\n%s", afterView)
	}
}

func numberedRows(prefix string, n int) []table.Row {
	rows := make([]table.Row, n)
	for i := range rows {
		rows[i] = table.Row{prefix + strconv.Itoa(i)}
	}
	return rows
}

func paddedRows(prefix string, n int) []table.Row {
	rows := make([]table.Row, n)
	for i := range rows {
		rows[i] = table.Row{fmt.Sprintf("%s%02d", prefix, i)}
	}
	return rows
}

func firstVisibleRow(t *testing.T, view, prefix string, n int) int {
	t.Helper()
	for i := 0; i < n; i++ {
		if strings.Contains(view, fmt.Sprintf("%s%02d", prefix, i)) {
			return i
		}
	}
	t.Fatalf("no %q row visible in:\n%s", prefix, view)
	return -1
}

func TestSelectionDelegatesToKeys(t *testing.T) {
	tv := New[int](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"0"}, {"1"}, {"2"}, {"3"}},
		[]int{0, 1, 2, 3},
	)
	selectable := func(i int, key int) bool { return key != 2 }

	if !tv.ToggleMark(selectable) {
		t.Fatal("toggle should mark row 0")
	}
	tv.SetCursor(3)
	if !tv.MarkRange(selectable) {
		t.Fatal("range should mark selectable rows")
	}
	for _, key := range []int{0, 1, 3} {
		if !tv.Marked(key) {
			t.Fatalf("missing mark %d in %#v", key, tv.Marks())
		}
	}
	if tv.Marked(2) {
		t.Fatalf("unselectable key marked: %#v", tv.Marks())
	}
	got := tv.OrderedMarked()
	if len(got) != 3 || got[0] != 0 || got[1] != 1 || got[2] != 3 {
		t.Fatalf("ordered marks = %v, want [0 1 3]", got)
	}
}

func TestClearMarksReportsChange(t *testing.T) {
	tv := New[string](table.New())
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"a"}},
		[]string{"a"},
	)
	tv.ToggleMark(nil)

	if !tv.ClearMarks() {
		t.Fatal("clear should report changed state")
	}
	if tv.ClearMarks() {
		t.Fatal("second clear should report no change")
	}
}

func TestMarkedOrSelectedReturnsMarkedKeysInRowOrder(t *testing.T) {
	tv := New[string](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"a"}, {"b"}, {"c"}},
		[]string{"a", "b", "c"},
	)
	tv.SetMarks(map[string]struct{}{"c": {}, "a": {}})

	got := tv.MarkedOrSelected(nil)

	want := []string{"a", "c"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
}

func TestMarkedOrSelectedFallsBackToCursorWithoutMarks(t *testing.T) {
	tv := New[string](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"a"}, {"b"}, {"c"}},
		[]string{"a", "b", "c"},
	)
	tv.SetCursor(1)

	got := tv.MarkedOrSelected(nil)

	want := []string{"b"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
}

// TestMarkedOrSelectedReturnsNilWhenCursorUnselectable pins the no-marks
// branch: when the cursor row itself fails the selectable predicate, the
// fallback must yield nil rather than the unselectable cursor key.
func TestMarkedOrSelectedReturnsNilWhenCursorUnselectable(t *testing.T) {
	tv := New[int](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"0"}, {"1"}, {"2"}},
		[]int{0, 1, 2},
	)
	tv.SetCursor(2)

	if got := tv.MarkedOrSelected(func(i int, _ int) bool { return i != 2 }); got != nil {
		t.Fatalf("selection = %v, want nil for unselectable cursor", got)
	}
}

func TestMarkedOrSelectedFiltersTargets(t *testing.T) {
	tv := New[int](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"0"}, {"1"}, {"2"}},
		[]int{0, 1, 2},
	)
	tv.SetMarks(map[int]struct{}{1: {}, 2: {}})

	got := tv.MarkedOrSelected(func(_ int, key int) bool { return key != 1 })

	want := []int{2}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
}

func TestMarkedOrSelectedDoesNotFallBackWhenCurrentMarksAreUnselectable(t *testing.T) {
	tv := New[int](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"0"}, {"1"}, {"2"}},
		[]int{0, 1, 2},
	)
	tv.SetCursor(0)
	tv.SetMarks(map[int]struct{}{1: {}})

	got := tv.MarkedOrSelected(func(_ int, key int) bool { return key != 1 })

	if len(got) != 0 {
		t.Fatalf("selection = %v, want empty selection", got)
	}
}

func TestMarkedOrSelectedFallsBackWhenOnlyStaleMarksRemain(t *testing.T) {
	tv := New[string](table.New(table.WithFocused(true)))
	tv.SetData(
		[]table.Column{{Title: "A", Width: 10}},
		[]table.Row{{"a"}, {"b"}},
		[]string{"a", "b"},
	)
	tv.SetCursor(1)
	tv.SetMarks(map[string]struct{}{"stale": {}})

	got := tv.MarkedOrSelected(nil)

	want := []string{"b"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("selection = %v, want %v", got, want)
	}
}
