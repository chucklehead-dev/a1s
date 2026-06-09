package main

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/fetch"
	"github.com/chucklehead-dev/a1s/internal/props"
)

// restore re-seeds the screen from a session listCacheEntry on a (scope, type)
// cache hit, instead of paging ListResources from scratch. It copies in the raw
// ids/listProps/nextToken (slices are cloned defensively so later appends here
// don't mutate the cached entry, and vice-versa) and re-derives every row from
// the LIVE fetch cache via cellValues — so a detail refreshed while the user was
// on another type shows fresh, not frozen. loading stays false because the
// cached pagination is restored verbatim (no fetch in flight); the empty-state
// status is re-applied to match what the page handler would have set. Returns
// ensureDetails so the detail window around the (reset) cursor is re-primed;
// missing details are re-fetched lazily, the list rows themselves are whole.
func (s *resourceListScreen) restore(m *model, entry *listCacheEntry) tea.Cmd {
	s.ids = slices.Clone(entry.ids)
	s.scopes = slices.Clone(entry.scopes)
	if len(s.scopes) != len(s.ids) {
		scope := m.browseScope()
		s.scopes = make([]browseScope, len(s.ids))
		for i := range s.scopes {
			s.scopes[i] = scope
		}
	}
	s.listProps = slices.Clone(entry.listProps)
	s.nextToken = entry.nextToken
	s.loading = false
	s.fillAll = false
	s.columnOffset = 0
	s.scopeFallback = m.browseScope()
	s.filterQuery = ""
	s.err = "" // restoring cached rows supersedes any prior page error
	s.idIndex = make(map[string]int, len(s.ids))
	s.refIndex = make(map[resourceRef]int, len(s.ids))
	for i, id := range s.ids {
		s.idIndex[id] = i
		s.refIndex[resourceRef{scope: s.scopeAt(m, i), identifier: id}] = i
	}
	s.rows = s.buildRows(m)
	s.setTable(m, s.columns(), s.rows)
	s.tbl.SetCursor(0)
	if len(s.rows) == 0 {
		m.status = "no resources of this type in this scope/region"
	} else {
		m.status = ""
	}
	// Re-classify from the restored rows so the ensureDetails gate is correct on a
	// session-cache restore too (no fresh page is loaded on this path).
	m.classifyPrefetch()
	return s.ensureDetails(m)
}

// cache writes the screen's current paged list state back into the session cache
// under the live (scope, type) key, so a later return to this type restores it.
// It stores ONLY raw data (ids/listProps/nextToken); rows are re-derived on
// restore from the live fetch cache, never frozen. Called after every page append
// so the cached entry always matches what is displayed. Clones the slices so a
// later append on the screen doesn't retroactively mutate the cached entry.
func (s *resourceListScreen) cache(m *model) {
	if m.listCache == nil {
		return
	}
	m.listCache[m.listKey(m.aws.typeName)] = &listCacheEntry{
		ids:       slices.Clone(s.ids),
		scopes:    slices.Clone(s.scopes),
		listProps: slices.Clone(s.listProps),
		nextToken: s.nextToken,
	}
}

func (s *resourceListScreen) handleResourcesPage(m *model, msg resourcesPageMsg) tea.Cmd {
	// Guard against stale pages: a different type/scope, or a superseded
	// generation of the same type/scope (an in-flight page-fill that 'r'
	// refresh left running — refresh keeps the type/scope but bumps gen).
	scope := msg.browseScope(m)
	if msg.gen != m.gen || msg.typeName != m.aws.typeName || !scope.matches(m.browseScope()) {
		return nil
	}
	s.err = "" // a successful page supersedes any prior page error
	if m.activeGroupScopeID != "" {
		m.noteGroupPageDone()
		s.loading = m.groupPageLoads > 0
	} else {
		s.loading = false
		m.spinnerActive = false
	}
	base := len(s.ids)
	s.ids = append(s.ids, msg.ids...)
	for i := range msg.ids {
		s.scopes = append(s.scopes, pageRowScope(msg, i, msg.scope.withFallback(scope)))
	}
	s.listProps = append(s.listProps, msg.props...)
	if m.activeGroupScopeID == "" {
		s.nextToken = msg.nextToken
		if s.nextToken == nil {
			s.fillAll = false
		}
	}
	for i, id := range msg.ids {
		idx := base + i
		rowScope := s.scopeAt(m, idx)
		s.idIndex[id] = idx
		s.refIndex[resourceRef{scope: rowScope, identifier: id}] = idx
	}
	s.rows = s.buildRows(m)
	// Set columns together with rows: both derive from s.cols, so the table can
	// never render a row against a mismatched column count. Without this, a
	// SetColumns from an earlier setSize (run while s.cols was still empty, or
	// skipped entirely when width was 0) leaves the table with a stale column count
	// and the multi-cell rows here panic table.renderRow. Mirrors rebuildAllRows.
	s.setTable(m, s.columns(), s.rows)
	if len(s.rows) == 0 {
		m.status = "no resources of this type in this scope/region"
	} else {
		m.status = ""
	}
	// Mirror the freshly-appended page into the session list cache so a later
	// return to this (scope, type) restores it instead of re-paging. Cached after
	// every append (including the partial mid-pagination state with a non-nil
	// nextToken) so the entry always matches what is displayed; restore resumes
	// pagination from that nextToken.
	s.cache(m)
	// On the first page, (re)classify whether this type needs a detail prefetch
	// (ListResources sparse, or selected columns exceed it) so the ensureDetails
	// gate below reflects the freshly-sampled data.
	if base == 0 {
		m.classifyPrefetch()
	}
	// Fill the detail window around the cursor, and keep paging in rows until the
	// buffer reaches prefetchAhead beyond the cursor (chains page-by-page).
	if m.activeGroupScopeID != "" {
		rowScope := msg.scope
		if rowScope.empty() && msg.scopeKey != "" {
			rowScope = browseScopeFromCacheKey(msg.scopeKey)
		}
		rowScope = rowScope.withFallback(scope)
		nextPage := m.loadNextGroupResourcePage(rowScope, msg.nextToken)
		s.loading = m.groupPageLoads > 0
		return tea.Batch(s.ensureDetails(m), nextPage)
	}
	return tea.Batch(s.ensureDetails(m), s.maybeFillPages(m))
}

// ensureDetails asks the fetcher to fetch details for the rows in the current
// detail window (around the cursor). No-op when the fetcher is absent, or when the
// type doesn't need a background detail prefetch (its list columns come straight
// from ListResources — see model.shouldPrefetchDetails); full detail is still
// fetched on demand when the user opens a resource (openDetail, priority lane).
func (s *resourceListScreen) ensureDetails(m *model) tea.Cmd {
	if m.fetch == nil || len(s.ids) == 0 {
		return nil
	}
	if !m.shouldPrefetchDetails(m.aws.typeName) {
		return nil
	}
	indexes := s.filteredRowIndexes(s.columnWindow(), s.rows)
	if len(indexes) == 0 {
		return nil
	}
	lo, hi := m.fetch.DetailWindow(len(indexes), s.tbl.Cursor())
	for i := lo; i < hi; i++ {
		if i < 0 || i >= len(indexes) {
			continue
		}
		if req, ok := s.detailRequestAt(m, indexes[i], false); ok {
			m.fetch.EnqueueDetailRequest(req)
		}
	}
	return nil
}

func (s *resourceListScreen) ensureAllDetails(m *model) tea.Cmd {
	if m.fetch == nil || len(s.ids) == 0 {
		return nil
	}
	if !m.shouldPrefetchDetails(m.aws.typeName) {
		return nil
	}
	for i := range s.ids {
		if req, ok := s.detailRequestAt(m, i, false); ok {
			m.fetch.EnqueueDetailRequest(req)
		}
	}
	return nil
}

func (s *resourceListScreen) detailRequestAt(m *model, idx int, priority bool) (fetch.DetailRequest, bool) {
	if m == nil || m.aws == nil || idx < 0 || idx >= len(s.ids) {
		return fetch.DetailRequest{}, false
	}
	req, err := m.detailRequestForRef(resourceRef{scope: s.scopeAt(m, idx), identifier: s.ids[idx]}, priority)
	if err != nil {
		return fetch.DetailRequest{}, false
	}
	return req, true
}

// representativeRow returns the first non-empty raw ListResources Properties
// blob, used to classify whether the type needs detail prefetch. false when no
// usable row is loaded yet.
func (s *resourceListScreen) representativeRow() (string, bool) {
	for _, p := range s.listProps {
		if strings.TrimSpace(p) != "" {
			return p, true
		}
	}
	return "", false
}

// prefetchNeeded reports whether a type — represented by a ListResources row raw
// and the selected columns cols — needs a GetResource detail prefetch to populate
// the list: true when ListResources returns only the identifier (a single
// top-level key), OR when a selected column isn't resolvable from the row (its
// value must come from GetResource). When neither holds, the columns are already
// in the page, so no background prefetch is needed.
func prefetchNeeded(raw string, cols []string) bool {
	propertyCols := resourcePropertyColumns(cols)
	if len(cols) > 0 && len(propertyCols) == 0 {
		return false
	}
	if len(props.TopLevelKeys(raw)) <= 1 {
		return true
	}
	found := props.ParsePropsKeys(&raw, propertyCols)
	for _, c := range propertyCols {
		if _, ok := found[c]; !ok {
			return true
		}
	}
	return false
}

// prefetchAhead is the number of rows we try to keep loaded beyond the cursor,
// clamped to at least one page (a page is the indivisible fetch unit).
func (s *resourceListScreen) prefetchAhead(m *model) int {
	ahead := m.fetchCfg.PrefetchAhead
	if ahead < m.fetchCfg.PageSize {
		ahead = m.fetchCfg.PageSize
	}
	return ahead
}

// maybeFillPages proactively pages in more ListResources rows so the loaded set
// always extends ~prefetchAhead rows beyond the cursor. It chains across page
// deliveries — the resourcesPageMsg handler calls it again on each arrival — so
// entering a list eagerly fills several pages ahead without the user scrolling,
// and scrolling toward the end tops the buffer back up. Only one page is in
// flight at a time (s.loading guards re-entry); pagination is inherently
// sequential because each page needs the previous page's nextToken. Returns nil
// (no fetch) when already loading, fully loaded (nextToken==nil), or the buffer
// ahead of the cursor is already deep enough.
func (s *resourceListScreen) maybeFillPages(m *model) tea.Cmd {
	if s.loading || s.nextToken == nil {
		return nil
	}
	if !s.fillAll && len(s.rows)-s.tbl.Cursor() >= s.prefetchAhead(m) {
		return nil
	}
	s.loading = true
	m.spinnerActive = true
	return tea.Batch(m.spinner.Tick, loadResourcesForScopeCmd(m.resourceLister(), m.gen, m.aws.typeName, m.browseScope(), s.nextToken, m.fetchCfg.PageSize))
}
