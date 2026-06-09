package main

import (
	"strings"

	"charm.land/bubbles/v2/table"
)

// buildResourceColumns computes the resource-list table columns: "Identifier"
// leads, the selected property columns split the remainder. With no selected
// columns Identifier takes the full width; a non-positive width defaults to 80.
// Identifier is content-aware when row IDs are available so short IDs do not
// reserve a large empty strip. Long IDs still cap near the historical 40%
// allocation so property columns keep usable width.
func buildResourceColumns(width int, cols []string, ids ...string) []table.Column {
	w := width
	if w <= 0 {
		w = 80
	}
	if len(cols) == 0 {
		return []table.Column{{Title: "Identifier", Width: w}}
	}
	idW := identifierColumnWidth(w, len(cols), ids)
	rest := w - idW
	per := rest / len(cols)
	if per < 8 {
		per = 8
	}
	out := []table.Column{{Title: "Identifier", Width: idW}}
	for _, k := range cols {
		out = append(out, table.Column{Title: k, Width: per})
	}
	return out
}

type resourceColumnWindow struct {
	columns []table.Column
	indexes []int
}

const minResourceDataColumnWidth = 8

func (s *resourceListScreen) columnWindow() resourceColumnWindow {
	width := s.tableWidth()
	indexes := []int{}
	columns := []table.Column{}
	rowOffset := 0
	markWidth := 0
	if s.showMarkColumn() {
		columns = append(columns, table.Column{Title: "M", Width: 1})
		indexes = append(indexes, 0)
		rowOffset = 1
		markWidth = 1
	}
	idBudget := width - markWidth
	if idBudget < 1 {
		idBudget = 1
	}
	idWidth := idBudget
	if len(s.cols) > 0 {
		idWidth = identifierColumnWidth(idBudget, len(s.cols), s.ids)
		if idWidth > idBudget {
			idWidth = idBudget
		}
		if idWidth < 1 {
			idWidth = 1
		}
	}
	columns = append(columns, table.Column{Title: "Identifier", Width: idWidth})
	indexes = append(indexes, rowOffset)
	if len(s.cols) == 0 {
		return resourceColumnWindow{columns: columns, indexes: indexes}
	}
	offset := s.clampedColumnOffset()
	remaining := len(s.cols) - offset
	visible := visibleResourceDataColumnCount(width-markWidth-idWidth, remaining)
	for i, colWidth := range distributeResourceDataColumnWidths(width-markWidth-idWidth, visible) {
		colIdx := offset + i
		columns = append(columns, table.Column{Title: s.cols[colIdx], Width: colWidth})
		indexes = append(indexes, rowOffset+1+colIdx)
	}
	return resourceColumnWindow{columns: columns, indexes: indexes}
}

func (s *resourceListScreen) tableWidth() int {
	if s.width > 0 {
		return s.width
	}
	return 80
}

func (s *resourceListScreen) maxColumnOffset() int {
	if len(s.cols) <= 1 {
		return 0
	}
	return len(s.cols) - 1
}

func (s *resourceListScreen) clampedColumnOffset() int {
	maxOffset := s.maxColumnOffset()
	if s.columnOffset < 0 {
		return 0
	}
	if s.columnOffset > maxOffset {
		return maxOffset
	}
	return s.columnOffset
}

func (s *resourceListScreen) clampColumnOffset() {
	s.columnOffset = s.clampedColumnOffset()
}

func (s *resourceListScreen) panColumns(m *model, delta int) {
	old := s.columnOffset
	s.columnOffset += delta
	s.clampColumnOffset()
	if s.columnOffset == old {
		return
	}
	s.setTable(m, s.columns(), s.rows)
}

func (s *resourceListScreen) filterActive() bool {
	return strings.TrimSpace(s.filterQuery) != ""
}

func (s *resourceListScreen) matchCount() int {
	if !s.filterActive() {
		return len(s.rows)
	}
	return len(s.filteredRowIndexes(s.columnWindow(), s.rows))
}

func (s *resourceListScreen) applyFilter(m *model, query string) {
	if s.filterQuery == query {
		return
	}
	s.filterQuery = query
	s.setTable(m, s.columns(), s.rows)
	s.tbl.SetCursor(0)
}

func visibleResourceDataColumnCount(width, remaining int) int {
	if remaining <= 0 {
		return 0
	}
	if width < minResourceDataColumnWidth {
		return 1
	}
	count := width / minResourceDataColumnWidth
	if count < 1 {
		count = 1
	}
	if count > remaining {
		count = remaining
	}
	return count
}

func distributeResourceDataColumnWidths(width, count int) []int {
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

func (s *resourceListScreen) filteredRowIndexes(window resourceColumnWindow, rows []table.Row) []int {
	out := make([]int, 0, len(rows))
	query := strings.ToLower(strings.TrimSpace(s.filterQuery))
	if query == "" {
		for i := range rows {
			out = append(out, i)
		}
		return out
	}
	for i, row := range rows {
		if rowMatchesResourceFilter(row, window, query) {
			out = append(out, i)
		}
	}
	return out
}

func rowMatchesResourceFilter(row table.Row, window resourceColumnWindow, query string) bool {
	for i, idx := range window.indexes {
		if i < len(window.columns) && window.columns[i].Title == "M" {
			continue
		}
		if idx < 0 || idx >= len(row) {
			continue
		}
		if strings.Contains(strings.ToLower(row[idx]), query) {
			return true
		}
	}
	return false
}

func (s *resourceListScreen) visibleRowsForIndexes(rows []table.Row, window resourceColumnWindow, indexes []int) []table.Row {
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

func (s *resourceListScreen) visibleRows(rows []table.Row) []table.Row {
	window := s.columnWindow()
	return s.visibleRowsForIndexes(rows, window, s.filteredRowIndexes(window, rows))
}

func (s *resourceListScreen) setVisibleTable() {
	s.setTable(nil, s.columns(), s.rows)
}

func identifierColumnWidth(tableWidth, propertyColumnCount int, ids []string) int {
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
