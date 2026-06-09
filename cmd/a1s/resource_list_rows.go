package main

import (
	"slices"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/props"
)

const (
	resourceColumnAccountID = "AccountID"
	resourceColumnRegion    = "Region"
)

var resourceMetadataColumns = []string{resourceColumnAccountID, resourceColumnRegion}

func isResourceMetadataColumn(column string) bool {
	switch column {
	case resourceColumnAccountID, resourceColumnRegion:
		return true
	default:
		return false
	}
}

func withResourceMetadataColumns(cols []string) []string {
	out := slices.Clone(resourceMetadataColumns)
	for _, col := range cols {
		if !slices.Contains(out, col) {
			out = append(out, col)
		}
	}
	return out
}

func resourcePropertyColumns(cols []string) []string {
	out := make([]string, 0, len(cols))
	for _, col := range cols {
		if !isResourceMetadataColumn(col) {
			out = append(out, col)
		}
	}
	return out
}

func resourceMetadataValue(origin groupOrigin, column string) (string, bool) {
	switch column {
	case resourceColumnAccountID:
		return origin.AccountID, true
	case resourceColumnRegion:
		return origin.Region, true
	default:
		return "", false
	}
}

func (s *resourceListScreen) scopeAt(m *model, idx int) browseScope {
	if idx >= 0 && idx < len(s.scopes) && !s.scopes[idx].empty() {
		return s.scopes[idx]
	}
	if m != nil {
		return m.browseScope()
	}
	return s.scopeFallback
}

func (s *resourceListScreen) detailLookupForScope(m *model, scope browseScope) resourceDetailLookup {
	if m == nil || m.fetch == nil || m.aws == nil {
		return nil
	}
	scopeKey, typeName := scope.cacheKey(), m.aws.typeName
	return func(identifier string) (string, bool) {
		return m.fetch.Cached(scopeKey, typeName, identifier)
	}
}

func (s *resourceListScreen) buildRows(m *model) []table.Row {
	rows := make([]table.Row, 0, len(s.ids))
	for i, id := range s.ids {
		raw := ""
		if i < len(s.listProps) {
			raw = s.listProps[i]
		}
		rows = append(rows, s.buildRow(m, i, id, raw))
	}
	return rows
}

func (s *resourceListScreen) buildRow(m *model, idx int, id, raw string) table.Row {
	row := s.buildDataRow(m, idx, id, raw)
	return s.withMarkCell(m, idx, row)
}

func (s *resourceListScreen) buildDataRow(m *model, idx int, id, raw string) table.Row {
	origin := groupOrigin{}
	scope := s.scopeAt(m, idx)
	if m != nil {
		origin = m.originForScope(scope)
	}
	return buildResourceRowWithOrigin(id, raw, s.cols, s.detailLookupForScope(m, scope), origin)
}

func buildResourceRowWithOrigin(id, listRaw string, cols []string, lookup resourceDetailLookup, origin groupOrigin) table.Row {
	raw := listRaw
	if lookup != nil {
		if detail, ok := lookup(id); ok {
			raw = detail
		}
	}
	vals := props.ParsePropsKeys(&raw, resourcePropertyColumns(cols))
	row := make(table.Row, 0, len(cols)+1)
	row = append(row, id)
	for _, k := range cols {
		if v, ok := resourceMetadataValue(origin, k); ok {
			row = append(row, v)
			continue
		}
		row = append(row, vals[k])
	}
	return row
}

func (s *resourceListScreen) withMarkCell(m *model, idx int, row table.Row) table.Row {
	if !s.showMarkColumn() {
		return row
	}
	mark := ""
	if s.rowMarked(m, idx) {
		mark = "*"
	}
	return append(table.Row{mark}, row...)
}

func (s *resourceListScreen) showMarkColumn() bool {
	return s.tbl.MarkCount() > 0
}

func (s *resourceListScreen) rowMarked(m *model, idx int) bool {
	if idx < 0 || idx >= len(s.ids) {
		return false
	}
	return s.tbl.Marked(s.rowKeyAt(m, idx))
}

func (s *resourceListScreen) markCount() int {
	return s.tbl.MarkCount()
}

func (s *resourceListScreen) toggleCurrentMark(m *model) {
	if s.tbl.ToggleMark(selectableResourceRef) {
		s.rebuildAllRows(m)
	}
}

func (s *resourceListScreen) markRangeToCursor(m *model) {
	if s.tbl.MarkRange(selectableResourceRef) {
		s.rebuildAllRows(m)
	}
}

func (s *resourceListScreen) nearestMarkedRow(m *model, cursor int) int {
	keys := s.rowKeys(m)
	best := -1
	bestDist := len(keys) + 1
	for i, key := range keys {
		if !s.tbl.Marked(key) {
			continue
		}
		dist := i - cursor
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist || (dist == bestDist && (best < 0 || i < best)) {
			best = i
			bestDist = dist
		}
	}
	return best
}

func (s *resourceListScreen) clearMarks(m *model) {
	if s.tbl.ClearMarks() {
		s.rebuildAllRows(m)
	}
}

func pageRowScope(msg resourcesPageMsg, idx int, fallback browseScope) browseScope {
	if idx >= 0 && idx < len(msg.scopes) && !msg.scopes[idx].empty() {
		return msg.scopes[idx]
	}
	return fallback
}

// cellValues derives the selected-column cells for one resource from the best
// available source: origin metadata, the fetcher's detail cache (full
// GetResource properties) if present, else the raw ListResources properties
// (usually just the identifier).
func (s *resourceListScreen) cellValues(m *model, idx int) []string {
	raw := ""
	if idx >= 0 && idx < len(s.listProps) {
		raw = s.listProps[idx]
	}
	row := s.buildDataRow(m, idx, s.ids[idx], raw)
	return row[1:]
}

// rebuildRow re-derives one row's cells from current data + selected columns.
func (s *resourceListScreen) rebuildRow(m *model, idx int) {
	if idx < 0 || idx >= len(s.rows) {
		return
	}
	raw := ""
	if idx < len(s.listProps) {
		raw = s.listProps[idx]
	}
	s.rows[idx] = s.buildRow(m, idx, s.ids[idx], raw)
}

// rebuildAllRows re-derives every row's cells (after a column-selection change)
// and refreshes the table columns + rows. No refetch.
func (s *resourceListScreen) rebuildAllRows(m *model) {
	s.rows = s.buildRows(m)
	s.setTable(m, s.columns(), s.rows)
}

// setTable updates columns and rows without ever letting bubbles/table render a
// row against a mismatched column count. Its renderRow indexes columns by row
// cell index, so saving fewer/more columns while old rows are still installed can
// panic during SetColumns/SetRows viewport refresh.
func (s *resourceListScreen) setTable(m *model, cols []table.Column, rows []table.Row) {
	if m != nil {
		s.scopeFallback = m.browseScope()
	}
	s.clampColumnOffset()
	window := s.columnWindow()
	indexes := s.filteredRowIndexes(window, rows)
	s.tbl.SetData(window.columns, s.visibleRowsForIndexes(rows, window, indexes), s.rowKeysForIndexes(m, indexes))
}

func (s *resourceListScreen) rowKeyAt(m *model, idx int) resourceRef {
	if idx < 0 || idx >= len(s.ids) {
		return resourceRef{}
	}
	return resourceRef{scope: s.scopeAt(m, idx), identifier: s.ids[idx]}
}

func (s *resourceListScreen) rowKeys(m *model) []resourceRef {
	keys := make([]resourceRef, 0, len(s.ids))
	for i := range s.ids {
		keys = append(keys, s.rowKeyAt(m, i))
	}
	return keys
}

func (s *resourceListScreen) rowKeysForIndexes(m *model, indexes []int) []resourceRef {
	keys := make([]resourceRef, 0, len(indexes))
	for _, idx := range indexes {
		keys = append(keys, s.rowKeyAt(m, idx))
	}
	return keys
}

func selectableResourceRef(_ int, ref resourceRef) bool {
	return ref.identifier != ""
}

// patchDetail updates the row for identifier in the current browse scope (if
// loaded) after its detail JSON is cached. Returns true if a row was patched.
func (s *resourceListScreen) patchDetail(m *model, identifier string) bool {
	return s.patchDetailRef(m, resourceRef{scope: m.browseScope(), identifier: identifier})
}

// patchDetailRef updates the row for a specific origin+identifier. Grouped
// browsing can load the same identifier from multiple contexts; the origin is
// part of the row identity so a late detail result only patches its own row.
func (s *resourceListScreen) patchDetailRef(m *model, ref resourceRef) bool {
	ref = ref.withScopeFallback(m.browseScope())
	i, ok := s.refIndex[ref]
	if !ok {
		return false
	}
	s.rebuildRow(m, i)
	s.setTable(m, s.columns(), s.rows)
	return true
}
