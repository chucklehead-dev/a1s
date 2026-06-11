package browse

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// restore re-seeds the screen from a session ListCacheEntry on a (scope, type)
// cache hit, instead of paging ListResources from scratch. It copies in the raw
// ids/listProps/nextToken (slices are cloned defensively so later appends here
// don't mutate the cached entry, and vice-versa) and re-derives every row from
// the LIVE fetch cache via cellValues — so a detail refreshed while the user was
// on another type shows fresh, not frozen. loading stays false because the
// cached pagination is restored verbatim (no fetch in flight); the empty-state
// status is re-applied to match what the page handler would have set. Returns
// ensureDetails so the detail window around the (reset) cursor is re-primed;
// missing details are re-fetched lazily, the list rows themselves are whole.
func (s *ListScreen) Restore(h Host, entry *ListCacheEntry) tea.Cmd {
	s.IDs = slices.Clone(entry.IDs)
	s.Scopes = slices.Clone(entry.Scopes)
	if len(s.Scopes) != len(s.IDs) {
		scope := h.Snapshot().Scope
		s.Scopes = make([]Scope, len(s.IDs))
		for i := range s.Scopes {
			s.Scopes[i] = scope
		}
	}
	s.ListProps = slices.Clone(entry.ListProps)
	s.NextToken = entry.NextToken
	s.Loading = false
	s.FillAll = false
	s.ColumnOffset = 0
	s.ScopeFallback = h.Snapshot().Scope
	s.FilterQuery = ""
	s.Err = "" // restoring cached rows supersedes any prior page error
	s.IDIndex = make(map[string]int, len(s.IDs))
	s.RefIndex = make(map[Ref]int, len(s.IDs))
	for i, id := range s.IDs {
		s.IDIndex[id] = i
		s.RefIndex[Ref{Scope: s.ScopeAt(h, i), Identifier: id}] = i
	}
	// A cache restore brings fresh data: stale markers from the previous visit
	// are no longer relevant.
	s.StaleIDs = nil
	s.Rows = s.buildRows(h)
	s.setTable(h, s.VisibleColumns(), s.Rows)
	s.Tbl.SetCursor(0)
	if len(s.Rows) == 0 {
		h.SetStatus("no resources of this type in this scope/region")
	} else {
		h.SetStatus("")
	}
	// Re-classify from the restored rows so the ensureDetails gate is correct on a
	// session-cache restore too (no fresh page is loaded on this path).
	s.ClassifyPrefetch(h)
	return s.EnsureDetails(h)
}

// cache writes the screen's current paged list state back into the session cache
// under the live (scope, type) key, so a later return to this type restores it.
// It stores ONLY raw data (ids/listProps/nextToken); rows are re-derived on
// restore from the live fetch cache, never frozen. Called after every page append
// so the cached entry always matches what is displayed. Clones the slices so a
// later append on the screen doesn't retroactively mutate the cached entry.
func (s *ListScreen) cache(h Host) {
	sess := h.Session()
	if sess.ListCache == nil {
		return
	}
	snap := h.Snapshot()
	sess.ListCache[ListKeyFor(snap.Scope, snap.TypeName)] = &ListCacheEntry{
		IDs:       slices.Clone(s.IDs),
		Scopes:    slices.Clone(s.Scopes),
		ListProps: slices.Clone(s.ListProps),
		NextToken: s.NextToken,
	}
}

// PageFlow carries the app-side group-browse bookkeeping into ApplyPage so
// the list screen never learns about group runtimes. The zero value is the
// single-scope flow. The app wrapper performs the stale-guard and, for group
// browses, notes the completed page BEFORE constructing the flow.
type PageFlow struct {
	// Group marks a group browse: pagination state is per-member and owned by
	// the app's fan-out machinery, not by the screen's NextToken.
	Group bool
	// Loading reports whether member page loads remain in flight.
	Loading func() bool
	// Continue schedules the originating member's next page (nil cmd when its
	// pagination is complete).
	Continue func(rowScope Scope, nextToken *string) tea.Cmd
}

// ApplyPage appends one delivered ListResources page. The caller has already
// stale-guarded msg against the live snapshot.
func (c *Component) ApplyPage(h Host, msg PageMsg, flow PageFlow) tea.Cmd {
	s := &c.List
	scope := msg.Stamp.TargetScope(h.Snapshot())
	s.Err = "" // a successful page supersedes any prior page error
	if flow.Group {
		s.Loading = flow.Loading()
	} else {
		s.Loading = false
		h.SetBusy(false)
	}
	base := len(s.IDs)
	s.IDs = append(s.IDs, msg.IDs...)
	for i := range msg.IDs {
		s.Scopes = append(s.Scopes, pageRowScope(msg, i, msg.RowScope.WithFallback(scope)))
	}
	s.ListProps = append(s.ListProps, msg.Props...)
	if !flow.Group {
		s.NextToken = msg.NextToken
		if s.NextToken == nil {
			s.FillAll = false
		}
	}
	for i, id := range msg.IDs {
		idx := base + i
		rowScope := s.ScopeAt(h, idx)
		s.IDIndex[id] = idx
		s.RefIndex[Ref{Scope: rowScope, Identifier: id}] = idx
	}
	s.Rows = s.buildRows(h)
	// Set columns together with rows: both derive from s.Cols, so the table can
	// never render a row against a mismatched column count. Without this, a
	// SetColumns from an earlier setSize (run while s.Cols was still empty, or
	// skipped entirely when width was 0) leaves the table with a stale column count
	// and the multi-cell rows here panic table.renderRow. Mirrors rebuildAllRows.
	s.setTable(h, s.VisibleColumns(), s.Rows)
	if len(s.Rows) == 0 {
		h.SetStatus("no resources of this type in this scope/region")
	} else {
		h.SetStatus("")
	}
	// Mirror the freshly-appended page into the session list cache so a later
	// return to this (scope, type) restores it instead of re-paging. Cached after
	// every append (including the partial mid-pagination state with a non-nil
	// nextToken) so the entry always matches what is displayed; restore resumes
	// pagination from that nextToken.
	s.cache(h)
	// On the first page, (re)classify whether this type needs a detail prefetch
	// (ListResources sparse, or selected columns exceed it) so the ensureDetails
	// gate below reflects the freshly-sampled data.
	if base == 0 {
		s.ClassifyPrefetch(h)
	}
	// Fill the detail window around the cursor, and keep paging in rows until the
	// buffer reaches prefetchAhead beyond the cursor (chains page-by-page).
	if flow.Group {
		rowScope := msg.RowScope.WithFallback(scope)
		nextPage := flow.Continue(rowScope, msg.NextToken)
		s.Loading = flow.Loading()
		return tea.Batch(s.EnsureDetails(h), nextPage)
	}
	return tea.Batch(s.EnsureDetails(h), s.MaybeFillPages(h))
}

// ensureDetails asks the fetcher to fetch details for the rows in the current
// detail window (around the cursor). No-op when the fetcher is absent, or when the
// type doesn't need a background detail prefetch (its list columns come straight
// from ListResources — see model.shouldPrefetchDetails); full detail is still
// fetched on demand when the user opens a resource (openDetail, priority lane).
func (s *ListScreen) EnsureDetails(h Host) tea.Cmd {
	if h.Session().Fetch == nil || len(s.IDs) == 0 {
		return nil
	}
	if !h.Session().ShouldPrefetchDetails(h.Snapshot().TypeName) {
		return nil
	}
	// Displayed order (filtered + sorted): the cursor is a position in the
	// DISPLAYED rows, so the detail window must be mapped through the same
	// projection or a sorted list would prefetch the wrong rows.
	indexes := s.displayedRowIndexes(s.columnWindow(), s.Rows)
	if len(indexes) == 0 {
		return nil
	}
	lo, hi := h.Session().Fetch.DetailWindow(len(indexes), s.Tbl.Cursor())
	for i := lo; i < hi; i++ {
		if i < 0 || i >= len(indexes) {
			continue
		}
		if req, ok := s.detailRequestAt(h, indexes[i], false); ok {
			h.Session().Fetch.EnqueueDetailRequest(req)
		}
	}
	return nil
}

func (s *ListScreen) EnsureAllDetails(h Host) tea.Cmd {
	if h.Session().Fetch == nil || len(s.IDs) == 0 {
		return nil
	}
	if !h.Session().ShouldPrefetchDetails(h.Snapshot().TypeName) {
		return nil
	}
	for i := range s.IDs {
		if req, ok := s.detailRequestAt(h, i, false); ok {
			h.Session().Fetch.EnqueueDetailRequest(req)
		}
	}
	return nil
}

func (s *ListScreen) detailRequestAt(h Host, idx int, priority bool) (fetch.DetailRequest, bool) {
	if h == nil || !h.Snapshot().HasSession || idx < 0 || idx >= len(s.IDs) {
		return fetch.DetailRequest{}, false
	}
	req, err := h.DetailRequest(Ref{Scope: s.ScopeAt(h, idx), Identifier: s.IDs[idx]}, priority)
	if err != nil {
		return fetch.DetailRequest{}, false
	}
	return req, true
}

// representativeRow returns the first non-empty raw ListResources Properties
// blob, used to classify whether the type needs detail prefetch. false when no
// usable row is loaded yet.
func (s *ListScreen) RepresentativeRow() (string, bool) {
	for _, p := range s.ListProps {
		if strings.TrimSpace(p) != "" {
			return p, true
		}
	}
	return "", false
}

// prefetchAhead is the number of rows we try to keep loaded beyond the cursor,
// clamped to at least one page (a page is the indivisible fetch unit).
func (s *ListScreen) prefetchAhead(h Host) int {
	ahead := h.Session().FetchCfg.PrefetchAhead
	if ahead < h.Session().FetchCfg.PageSize {
		ahead = h.Session().FetchCfg.PageSize
	}
	return ahead
}

// maybeFillPages proactively pages in more ListResources rows so the loaded set
// always extends ~prefetchAhead rows beyond the cursor. It chains across page
// deliveries — the PageMsg handler calls it again on each arrival — so
// entering a list eagerly fills several pages ahead without the user scrolling,
// and scrolling toward the end tops the buffer back up. Only one page is in
// flight at a time (s.Loading guards re-entry); pagination is inherently
// sequential because each page needs the previous page's nextToken. Returns nil
// (no fetch) when already loading, fully loaded (nextToken==nil), or the buffer
// ahead of the cursor is already deep enough.
func (s *ListScreen) MaybeFillPages(h Host) tea.Cmd {
	if s.Loading || s.NextToken == nil {
		return nil
	}
	if !s.FillAll && len(s.Rows)-s.Tbl.Cursor() >= s.prefetchAhead(h) {
		return nil
	}
	s.Loading = true
	return tea.Batch(h.SetBusy(true), LoadPage(h.Lister(), h.Snapshot().Gen, h.Snapshot().TypeName, h.Snapshot().Scope, s.NextToken, h.Session().FetchCfg.PageSize))
}

// ClassifyPrefetch derives whether the current type needs detail prefetch
// from a representative ListResources row plus the selected columns.
func (s *ListScreen) ClassifyPrefetch(h Host) {
	snap := h.Snapshot()
	sess := h.Session()
	if sess.Prefetch == nil || !snap.HasSession {
		return
	}
	raw, ok := s.RepresentativeRow()
	if !ok {
		return
	}
	_ = sess.Prefetch.Set(snap.TypeName, PrefetchNeeded(raw, s.Cols))
}

// MarkedRefs returns the row identities of every marked row, in row order.
func (s *ListScreen) MarkedRefs(h Host) []Ref {
	if s.MarkCount() == 0 {
		return nil
	}
	refs := make([]Ref, 0, s.MarkCount())
	for i, id := range s.IDs {
		ref := Ref{Scope: s.ScopeAt(h, i), Identifier: id}
		if !s.Tbl.Marked(ref) {
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

// ExportColumns is the export header row: Identifier + the selected columns.
func (s *ListScreen) ExportColumns() []string {
	columns := make([]string, 0, len(s.Cols)+1)
	columns = append(columns, "Identifier")
	columns = append(columns, s.Cols...)
	return columns
}

// ExportRow derives one row's export values (identifier + selected-column
// cells, mark column stripped).
func (s *ListScreen) ExportRow(h Host, idx int) []string {
	if idx < 0 || idx >= len(s.IDs) {
		return nil
	}
	raw := ""
	if idx < len(s.ListProps) {
		raw = s.ListProps[idx]
	}
	row := s.buildRow(h, idx, s.IDs[idx], raw)
	if s.showMarkColumn() && len(row) > 0 {
		row = row[1:]
	}
	return append([]string(nil), row...)
}
