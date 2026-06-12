package browse

import (
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
)

type columnWindowSpec struct {
	columns []table.Column
	indexes []int
	// names carries each visible column's raw identity (no sort indicator),
	// "" for the mark column. CycleSort maps digit positions over it.
	names []string
}

const minDataColumnWidth = 8

func (s *ListScreen) columnWindow() columnWindowSpec {
	width := s.tableWidth()
	indexes := []int{}
	columns := []table.Column{}
	names := []string{}
	rowOffset := 0
	markWidth := 0
	if s.showMarkColumn() {
		columns = append(columns, table.Column{Title: "M", Width: 1})
		indexes = append(indexes, 0)
		names = append(names, "")
		rowOffset = 1
		markWidth = 1
	}
	idBudget := width - markWidth
	if idBudget < 1 {
		idBudget = 1
	}
	idWidth := idBudget
	if len(s.Cols) > 0 {
		idWidth = IdentifierColumnWidth(idBudget, len(s.Cols), s.IDs)
		if idWidth > idBudget {
			idWidth = idBudget
		}
		if idWidth < 1 {
			idWidth = 1
		}
	}
	columns = append(columns, table.Column{Title: s.sortIndicatorTitle(ImplicitIdentifierColumn), Width: idWidth})
	indexes = append(indexes, rowOffset)
	names = append(names, ImplicitIdentifierColumn)
	if len(s.Cols) == 0 {
		return columnWindowSpec{columns: columns, indexes: indexes, names: names}
	}
	offset := s.clampedColumnOffset()
	remaining := len(s.Cols) - offset
	visible := visibleDataColumnCount(width-markWidth-idWidth, remaining)
	for i, colWidth := range distributeDataColumnWidths(width-markWidth-idWidth, visible) {
		colIdx := offset + i
		columns = append(columns, table.Column{Title: s.sortIndicatorTitle(s.Cols[colIdx]), Width: colWidth})
		indexes = append(indexes, rowOffset+1+colIdx)
		names = append(names, s.Cols[colIdx])
	}
	return columnWindowSpec{columns: columns, indexes: indexes, names: names}
}

func (s *ListScreen) tableWidth() int {
	if s.width > 0 {
		return s.width
	}
	return 80
}

func (s *ListScreen) maxColumnOffset() int {
	if len(s.Cols) <= 1 {
		return 0
	}
	return len(s.Cols) - 1
}

func (s *ListScreen) clampedColumnOffset() int {
	maxOffset := s.maxColumnOffset()
	if s.ColumnOffset < 0 {
		return 0
	}
	if s.ColumnOffset > maxOffset {
		return maxOffset
	}
	return s.ColumnOffset
}

func (s *ListScreen) clampColumnOffset() {
	s.ColumnOffset = s.clampedColumnOffset()
}

func (s *ListScreen) panColumns(h Host, delta int) {
	old := s.ColumnOffset
	s.ColumnOffset += delta
	s.clampColumnOffset()
	if s.ColumnOffset == old {
		return
	}
	s.setTable(h, s.VisibleColumns(), s.Rows)
}

func (s *ListScreen) FilterActive() bool {
	return strings.TrimSpace(s.FilterQuery) != ""
}

func (s *ListScreen) MatchCount() int {
	if !s.FilterActive() {
		return len(s.Rows)
	}
	return len(s.filteredRowIndexes(s.columnWindow(), s.Rows))
}

func (s *ListScreen) ApplyFilter(h Host, query string) {
	if s.FilterQuery == query {
		return
	}
	s.FilterQuery = query
	s.setTable(h, s.VisibleColumns(), s.Rows)
	s.Tbl.SetCursor(0)
}

func visibleDataColumnCount(width, remaining int) int {
	if remaining <= 0 {
		return 0
	}
	if width < minDataColumnWidth {
		return 1
	}
	count := width / minDataColumnWidth
	if count < 1 {
		count = 1
	}
	if count > remaining {
		count = remaining
	}
	return count
}

func distributeDataColumnWidths(width, count int) []int {
	if count <= 0 {
		return nil
	}
	if width < count {
		width = count
	}
	per := width / count
	extra := width % count
	out := make([]int, count)
	for i := range out {
		out[i] = per
		if i < extra {
			out[i]++
		}
	}
	return out
}

func (s *ListScreen) filteredRowIndexes(window columnWindowSpec, rows []table.Row) []int {
	out := make([]int, 0, len(rows))
	query := strings.TrimSpace(s.FilterQuery)
	spec := filterspec.Parse(query)
	// An empty query or a not-yet-valid regex (inert spec) leaves the filter
	// inert: every row stays visible.
	if query == "" || spec.Inert() {
		for i := range rows {
			out = append(out, i)
		}
		return out
	}
	for i, row := range rows {
		if rowMatchesFilter(row, window, spec) {
			out = append(out, i)
		}
	}
	return out
}

// rowMatchesFilter reports whether the row stays visible: any visible cell
// (mark column excluded) matching the pattern, XOR'd with the spec's `!`
// inversion — so inverse(X) shows exactly the complement of match(X).
func rowMatchesFilter(row table.Row, window columnWindowSpec, spec filterspec.Spec) bool {
	cells := make([]string, 0, len(window.indexes))
	for i, idx := range window.indexes {
		if i < len(window.columns) && window.columns[i].Title == "M" {
			continue
		}
		if idx < 0 || idx >= len(row) {
			continue
		}
		cells = append(cells, row[idx])
	}
	return spec.Match(cells)
}

func (s *ListScreen) visibleRowsForIndexes(rows []table.Row, window columnWindowSpec, indexes []int) []table.Row {
	out := make([]table.Row, 0, len(indexes))
	for _, rowIdx := range indexes {
		if rowIdx < 0 || rowIdx >= len(rows) {
			continue
		}
		row := rows[rowIdx]
		projected := make(table.Row, 0, len(window.indexes))
		for _, idx := range window.indexes {
			if idx >= 0 && idx < len(row) {
				projected = append(projected, row[idx])
			} else {
				projected = append(projected, "")
			}
		}
		out = append(out, projected)
	}
	return out
}

func (s *ListScreen) visibleRows(rows []table.Row) []table.Row {
	window := s.columnWindow()
	return s.visibleRowsForIndexes(rows, window, s.displayedRowIndexes(window, rows))
}

func (s *ListScreen) setVisibleTable() {
	s.setTable(nil, s.VisibleColumns(), s.Rows)
}

func IdentifierColumnWidth(tableWidth, propertyColumnCount int, ids []string) int {
	content := len("Identifier")
	for _, id := range ids {
		if len(id) > content {
			content = len(id)
		}
	}
	want := content + 2
	if want < len("Identifier") {
		want = len("Identifier")
	}
	historicalMax := tableWidth * 40 / 100
	if historicalMax < 20 {
		historicalMax = 20
	}
	if want > historicalMax {
		want = historicalMax
	}
	maxWithoutStarvingProperties := tableWidth - propertyColumnCount*8
	if maxWithoutStarvingProperties < len("Identifier") {
		return len("Identifier")
	}
	if want > maxWithoutStarvingProperties {
		return maxWithoutStarvingProperties
	}
	return want
}
