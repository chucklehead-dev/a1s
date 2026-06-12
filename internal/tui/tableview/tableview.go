// Package tableview wraps bubbles/table with keyed rows: safe row/column
// replacement that preserves cursor position and marks across rebuilds.
// Callers own row data, column projection, and what selection means.
// Contract: docs/components/tableview.md.
package tableview

import (
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
	"github.com/chucklehead-dev/a1s/internal/tui/selection"
)

// Model wraps bubbles/table with keyed selection and safe row/column updates.
type Model[K comparable] struct {
	tbl  table.Model
	keys []K
	sel  selection.Model[K]
	top  int
}

// New returns a tableview around tbl.
func New[K comparable](tbl table.Model) Model[K] {
	return Model[K]{tbl: tbl, sel: selection.New[K]()}
}

// Update delegates table interaction to the wrapped bubbles table.
func (m *Model[K]) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.tbl, cmd = m.tbl.Update(msg)
	m.updateTopForCursor()
	return cmd
}

func (m *Model[K]) View() string { return m.tbl.View() }

func (m *Model[K]) SetWidth(w int) {
	m.tbl.SetWidth(w)
	m.updateTopForCursor()
}
func (m *Model[K]) SetHeight(h int) {
	m.tbl.SetHeight(h)
	m.updateTopForCursor()
}
func (m *Model[K]) SetSize(w, h int) {
	m.SetWidth(w)
	m.SetHeight(h)
}

func (m *Model[K]) Cursor() int { return m.tbl.Cursor() }
func (m *Model[K]) SetCursor(n int) {
	m.tbl.SetCursor(n)
	m.updateTopForCursor()
}
func (m *Model[K]) Rows() []table.Row { return m.tbl.Rows() }
func (m *Model[K]) Columns() []table.Column {
	return m.tbl.Columns()
}

func (m *Model[K]) SetRows(rows []table.Row) {
	m.tbl.SetRows(rows)
	m.updateTopForCursor()
}
func (m *Model[K]) SetColumns(cols []table.Column) {
	m.tbl.SetColumns(cols)
	m.updateTopForCursor()
}

// SetData replaces columns, rows, and row keys. It clears rows before changing
// columns so bubbles/table never renders stale rows against a new column shape.
func (m *Model[K]) SetData(cols []table.Column, rows []table.Row, keys []K) {
	cursor := m.tbl.Cursor()
	if sameColumns(m.tbl.Columns(), cols) {
		replaceRows(&m.tbl, rows, cursor)
	} else {
		replaceDataAtTop(&m.tbl, cols, rows, cursor, m.top)
	}
	m.keys = append(m.keys[:0], keys...)
	m.updateTopForCursor()
}

// ReplaceData safely replaces columns and rows on a raw bubbles table. It keeps
// the existing viewport when the column shape is unchanged; otherwise it clears
// rows before changing columns so bubbles/table never renders stale rows against
// a new column shape, then reclamps the cursor when rows are present.
func ReplaceData(tbl *table.Model, cols []table.Column, rows []table.Row) {
	cursor := tbl.Cursor()
	if sameColumns(tbl.Columns(), cols) {
		replaceRows(tbl, rows, cursor)
		return
	}
	replaceDataVisible(tbl, cols, rows, cursor)
}

func replaceRows(tbl *table.Model, rows []table.Row, cursor int) {
	tbl.SetRows(rows)
	if len(rows) == 0 {
		tbl.GotoTop()
		tbl.SetCursor(0)
		return
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(rows) {
		cursor = len(rows) - 1
	}
	tbl.SetCursor(cursor)
}

func replaceDataVisible(tbl *table.Model, cols []table.Column, rows []table.Row, cursor int) {
	tbl.SetRows(nil)
	tbl.SetColumns(cols)
	tbl.SetRows(rows)
	if len(rows) == 0 {
		tbl.GotoTop()
		tbl.SetCursor(0)
		return
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(rows) {
		cursor = len(rows) - 1
	}
	tbl.GotoTop()
	tbl.MoveDown(cursor)
}

func replaceDataAtTop(tbl *table.Model, cols []table.Column, rows []table.Row, cursor, top int) {
	tbl.SetRows(nil)
	tbl.SetColumns(cols)
	tbl.SetRows(rows)
	if len(rows) == 0 {
		tbl.GotoTop()
		tbl.SetCursor(0)
		return
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(rows) {
		cursor = len(rows) - 1
	}
	top = clampTopForCursor(top, cursor, tbl.Height(), len(rows))
	bottom := min(len(rows)-1, top+max(1, tbl.Height())-1)
	tbl.GotoTop()
	tbl.MoveDown(bottom)
	if cursor < bottom {
		tbl.MoveUp(bottom - cursor)
	} else if cursor > bottom {
		tbl.MoveDown(cursor - bottom)
	}
}

func (m *Model[K]) updateTopForCursor() {
	m.top = clampTopForCursor(m.top, m.tbl.Cursor(), m.tbl.Height(), len(m.tbl.Rows()))
}

func clampTopForCursor(top, cursor, height, rows int) int {
	if rows <= 0 || cursor < 0 {
		return 0
	}
	if height < 1 {
		height = 1
	}
	if cursor >= rows {
		cursor = rows - 1
	}
	maxTop := max(0, rows-height)
	if top < 0 {
		top = 0
	}
	if top > maxTop {
		top = maxTop
	}
	if cursor < top {
		top = cursor
	}
	if cursor >= top+height {
		top = cursor - height + 1
	}
	if top < 0 {
		return 0
	}
	if top > maxTop {
		return maxTop
	}
	return top
}

func sameColumns(a, b []table.Column) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SetUnkeyedData safely replaces columns and rows, preserving cursor where
// possible. Existing keys are discarded.
func (m *Model[K]) SetUnkeyedData(cols []table.Column, rows []table.Row) {
	m.SetData(cols, rows, nil)
}

func (m *Model[K]) Keys() []K {
	return append([]K(nil), m.keys...)
}

func (m *Model[K]) SelectedKey() (K, bool) {
	cursor := m.tbl.Cursor()
	var zero K
	if cursor < 0 || cursor >= len(m.keys) {
		return zero, false
	}
	return m.keys[cursor], true
}

// MarkedOrSelected returns marked keys in current row order, or the selected
// cursor key when no current rows are marked. The selectable predicate filters
// action targets but does not make current unselectable marks fall back to the
// cursor.
func (m *Model[K]) MarkedOrSelected(selectable func(int, K) bool) []K {
	if m.sel.Count() > 0 {
		selected := make([]K, 0, m.sel.Count())
		foundCurrentMark := false
		for i, key := range m.keys {
			if !m.sel.Marked(key) {
				continue
			}
			foundCurrentMark = true
			if selectable != nil && !selectable(i, key) {
				continue
			}
			selected = append(selected, key)
		}
		if foundCurrentMark {
			return selected
		}
	}
	key, ok := m.SelectedKey()
	if !ok {
		return nil
	}
	if selectable != nil && !selectable(m.tbl.Cursor(), key) {
		return nil
	}
	return []K{key}
}

func (m *Model[K]) ToggleMark(selectable func(int, K) bool) bool {
	return m.sel.Toggle(m.keys, m.tbl.Cursor(), selectable)
}

func (m *Model[K]) MarkRange(selectable func(int, K) bool) bool {
	return m.sel.MarkRange(m.keys, m.tbl.Cursor(), selectable)
}

func (m *Model[K]) ClearMarks() bool { return m.sel.Clear() }
func (m *Model[K]) Marked(key K) bool {
	return m.sel.Marked(key)
}
func (m *Model[K]) MarkCount() int { return m.sel.Count() }
func (m *Model[K]) OrderedMarked() []K {
	return m.sel.Ordered(m.keys)
}
func (m *Model[K]) Marks() map[K]struct{} {
	return m.sel.Marks()
}
func (m *Model[K]) SetMarks(marks map[K]struct{}) {
	m.sel.SetMarks(marks)
}

// Filter is the filtered row projection for tableview consumers: it keeps the
// rows (and their parallel keys) whose matchable cells satisfy spec, in
// original order. cells selects which of a row's cells participate in the
// match — callers exclude non-data columns (a mark column, a cursor column)
// the same way browse's projection does; a nil cells selector matches against
// the whole row. An inert spec (empty query or a not-yet-valid `re:` regex)
// passes every row through, so a filter never hides rows while its pattern is
// still being typed.
//
// The grammar is single-sourced in internal/tui/filterspec; the `/` prompt and
// focus rules stay screen-owned, so this helper is pure (no state, no UI).
func Filter[K comparable](rows []table.Row, keys []K, spec filterspec.Spec, cells func(table.Row) []string) ([]table.Row, []K) {
	if spec.Inert() {
		return rows, keys
	}
	outRows := make([]table.Row, 0, len(rows))
	outKeys := make([]K, 0, len(keys))
	for i, row := range rows {
		matchable := row
		if cells != nil {
			matchable = cells(row)
		}
		if !spec.Match(matchable) {
			continue
		}
		outRows = append(outRows, row)
		if i < len(keys) {
			outKeys = append(outKeys, keys[i])
		}
	}
	return outRows, outKeys
}

// FilterRows is the keyless variant of Filter for tables that project rows
// without parallel keys.
func FilterRows(rows []table.Row, spec filterspec.Spec, cells func(table.Row) []string) []table.Row {
	out, _ := Filter[struct{}](rows, nil, spec, cells)
	return out
}

// ColumnSpec declares one column for FlexColumns: a fixed Width, or FlexMin
// for the single flexible column that absorbs leftover width.
type ColumnSpec struct {
	Title   string
	Width   int
	FlexMin int
}

// FlexColumns lays out columns in width: fixed columns keep their Width, and
// the (single) FlexMin column absorbs the remaining space, never dropping
// below its minimum.
func FlexColumns(width int, specs []ColumnSpec) []table.Column {
	fixed := 0
	flex := -1
	for i, spec := range specs {
		if spec.FlexMin > 0 {
			flex = i
			fixed += spec.FlexMin
			continue
		}
		fixed += spec.Width
	}
	if flex >= 0 {
		extra := width - fixed
		if extra > 0 {
			specs[flex].FlexMin += extra
		}
	}
	out := make([]table.Column, len(specs))
	for i, spec := range specs {
		w := spec.Width
		if spec.FlexMin > 0 {
			w = spec.FlexMin
		}
		out[i] = table.Column{Title: spec.Title, Width: w}
	}
	return out
}
