package browse

import (
	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/props"
)

func MetadataValue(origin Origin, column string) (string, bool) {
	switch column {
	case ColumnAccountID:
		return origin.AccountID, true
	case ColumnRegion:
		return origin.Region, true
	default:
		return "", false
	}
}

// ScopeAt resolves the row scope at idx, falling back to the live browse
// scope (or, with a nil Host, the recorded fallback — table resizes recompute
// keys without a host).
func (s *ListScreen) ScopeAt(h Host, idx int) Scope {
	if idx >= 0 && idx < len(s.Scopes) && !s.Scopes[idx].Empty() {
		return s.Scopes[idx]
	}
	if h != nil {
		return h.Snapshot().Scope
	}
	return s.ScopeFallback
}

func (s *ListScreen) detailLookupForScope(h Host, scope Scope) detailLookup {
	if h == nil || h.Session().Fetch == nil || !h.Snapshot().HasSession {
		return nil
	}
	scopeKey, typeName := scope.CacheKey(), h.Snapshot().TypeName
	fetcher := h.Session().Fetch
	return func(identifier string) (string, bool) {
		return fetcher.Cached(scopeKey, typeName, identifier)
	}
}

func (s *ListScreen) buildRows(h Host) []table.Row {
	rows := make([]table.Row, 0, len(s.IDs))
	for i, id := range s.IDs {
		raw := ""
		if i < len(s.ListProps) {
			raw = s.ListProps[i]
		}
		rows = append(rows, s.buildRow(h, i, id, raw))
	}
	return rows
}

// StalenessMarker is the dim indicator appended to the identifier cell of a
// stale row (a row whose resource was referenced in a WatchEventsMsg).  It is
// a single visible character chosen to survive narrow widths without consuming
// an extra column; it renders in the identifier cell so the mark gutter stays
// clean.
const StalenessMarker = " ·"

func (s *ListScreen) buildRow(h Host, idx int, id, raw string) table.Row {
	row := s.buildDataRow(h, idx, id, raw)
	return s.withMarkCell(h, idx, row)
}

func (s *ListScreen) buildDataRow(h Host, idx int, id, raw string) table.Row {
	origin := Origin{}
	scope := s.ScopeAt(h, idx)
	if h != nil {
		origin = h.Origin(scope)
	}
	row := buildRowWithOrigin(id, raw, s.Cols, s.detailLookupForScope(h, scope), origin)
	if s.StaleIDs[id] && len(row) > 0 {
		// Append the staleness marker to the identifier (first) cell.
		row[0] = row[0] + StalenessMarker
	}
	return row
}

// detailLookup resolves a row's cached detail JSON; detail values win
// over ListResources properties when present.
type detailLookup func(identifier string) (raw string, ok bool)

func buildRowWithOrigin(id, listRaw string, cols []string, lookup detailLookup, origin Origin) table.Row {
	raw := listRaw
	if lookup != nil {
		if detail, ok := lookup(id); ok {
			raw = detail
		}
	}
	vals := props.ParsePropsKeys(&raw, plainPropertyColumns(cols))
	var tags map[string]string
	tagsParsed := false
	row := make(table.Row, 0, len(cols)+1)
	row = append(row, id)
	for _, k := range cols {
		if v, ok := MetadataValue(origin, k); ok {
			row = append(row, v)
			continue
		}
		if IsTagColumn(k) {
			// Parse the Tags property once per row, lazily (most types have
			// no tag columns selected). Sparse until detail lands, like ARN.
			if !tagsParsed {
				tags = props.TagValues(raw)
				tagsParsed = true
			}
			row = append(row, tags[TagColumnKey(k)])
			continue
		}
		row = append(row, vals[k])
	}
	return row
}

func (s *ListScreen) withMarkCell(h Host, idx int, row table.Row) table.Row {
	if !s.showMarkColumn() {
		return row
	}
	mark := ""
	if s.rowMarked(h, idx) {
		mark = "*"
	}
	return append(table.Row{mark}, row...)
}

func (s *ListScreen) showMarkColumn() bool {
	return s.Tbl.MarkCount() > 0
}

func (s *ListScreen) rowMarked(h Host, idx int) bool {
	if idx < 0 || idx >= len(s.IDs) {
		return false
	}
	return s.Tbl.Marked(s.rowKeyAt(h, idx))
}

func (s *ListScreen) MarkCount() int {
	return s.Tbl.MarkCount()
}

func (s *ListScreen) ToggleCurrentMark(h Host) {
	if s.Tbl.ToggleMark(selectableRef) {
		s.RebuildAllRows(h)
	}
}

func (s *ListScreen) MarkRangeToCursor(h Host) {
	if s.Tbl.MarkRange(selectableRef) {
		s.RebuildAllRows(h)
	}
}

func (s *ListScreen) ClearMarks(h Host) {
	if s.Tbl.ClearMarks() {
		s.RebuildAllRows(h)
	}
}

func pageRowScope(msg PageMsg, idx int, fallback Scope) Scope {
	if idx >= 0 && idx < len(msg.Scopes) && !msg.Scopes[idx].Empty() {
		return msg.Scopes[idx]
	}
	return fallback
}

// cellValues derives the selected-column cells for one resource from the best
// available source: origin metadata, the fetcher's detail cache (full
// GetResource properties) if present, else the raw ListResources properties
// (usually just the identifier).
func (s *ListScreen) cellValues(h Host, idx int) []string {
	raw := ""
	if idx >= 0 && idx < len(s.ListProps) {
		raw = s.ListProps[idx]
	}
	row := s.buildDataRow(h, idx, s.IDs[idx], raw)
	return row[1:]
}

// rebuildRow re-derives one row's cells from current data + selected columns.
func (s *ListScreen) rebuildRow(h Host, idx int) {
	if idx < 0 || idx >= len(s.Rows) {
		return
	}
	raw := ""
	if idx < len(s.ListProps) {
		raw = s.ListProps[idx]
	}
	s.Rows[idx] = s.buildRow(h, idx, s.IDs[idx], raw)
}

// rebuildAllRows re-derives every row's cells (after a column-selection change)
// and refreshes the table columns + rows. No refetch.
func (s *ListScreen) RebuildAllRows(h Host) {
	s.Rows = s.buildRows(h)
	s.setTable(h, s.VisibleColumns(), s.Rows)
}

// setTable updates columns and rows without ever letting bubbles/table render a
// row against a mismatched column count. Its renderRow indexes columns by row
// cell index, so saving fewer/more columns while old rows are still installed can
// panic during SetColumns/SetRows viewport refresh.
func (s *ListScreen) setTable(h Host, cols []table.Column, rows []table.Row) {
	if h != nil {
		s.ScopeFallback = h.Snapshot().Scope
	}
	s.clampColumnOffset()
	window := s.columnWindow()
	indexes := s.displayedRowIndexes(window, rows)
	s.Tbl.SetData(window.columns, s.visibleRowsForIndexes(rows, window, indexes), s.rowKeysForIndexes(h, indexes))
}

func (s *ListScreen) rowKeyAt(h Host, idx int) Ref {
	if idx < 0 || idx >= len(s.IDs) {
		return Ref{}
	}
	return Ref{Scope: s.ScopeAt(h, idx), Identifier: s.IDs[idx]}
}

func (s *ListScreen) rowKeysForIndexes(h Host, indexes []int) []Ref {
	keys := make([]Ref, 0, len(indexes))
	for _, idx := range indexes {
		keys = append(keys, s.rowKeyAt(h, idx))
	}
	return keys
}

func selectableRef(_ int, ref Ref) bool {
	return ref.Identifier != ""
}

// patchDetail updates the row for identifier in the current browse scope (if
// loaded) after its detail JSON is cached. Returns true if a row was patched.
func (s *ListScreen) PatchDetail(h Host, identifier string) bool {
	return s.PatchDetailRef(h, Ref{Scope: h.Snapshot().Scope, Identifier: identifier})
}

// patchDetailRef updates the row for a specific origin+identifier. Grouped
// browsing can load the same identifier from multiple contexts; the origin is
// part of the row identity so a late detail result only patches its own row.
func (s *ListScreen) PatchDetailRef(h Host, ref Ref) bool {
	ref = ref.WithScopeFallback(h.Snapshot().Scope)
	i, ok := s.RefIndex[ref]
	if !ok {
		return false
	}
	s.rebuildRow(h, i)
	s.setTable(h, s.VisibleColumns(), s.Rows)
	return true
}
