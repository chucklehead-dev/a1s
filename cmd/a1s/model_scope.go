package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"log"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

func (m *model) openTypePalette() tea.Cmd {
	m.setOverlay(overlayTypePalette)
	m.status = ""
	return m.resourceType.enter(m)
}

// openColumnPicker opens the single-table column picker over the resource
// browser. It seeds marked rows from the type's current columns and candidate
// rows from the cached schema, fetching the schema if not yet cached.
func (m *model) openColumnPicker() tea.Cmd {
	m.overlay = overlayColumns
	m.status = ""
	current := m.browse.List.Cols
	if m.activeGroupScopeID != "" {
		current = browse.WithMetadataColumns(current)
	}
	key := m.schemaKey(m.aws.typeName)
	avail, cached := m.browse.Session.SchemaCols[key]
	if !cached {
		// Show observed keys immediately (may be empty); fetch the schema to refine.
		avail = m.observedColumns()
	}
	avail = browse.WithMetadataColumns(avail)
	cmd := m.browse.Columns.Open(avail, current)
	m.propagateSize()
	if cached {
		return cmd
	}
	m.spinnerActive = true
	return tea.Batch(cmd, m.spinner.Tick, browse.LoadSchemaColumns(m.schemaDescriber(), m.typeStore, m.aws.typeName, m.browseScopeKey()))
}

func (m *model) openGroupedErrors() tea.Cmd {
	if m.activeGroupScopeID == "" || len(m.groupBrowse.listingErrors) == 0 {
		return nil
	}
	m.overlay = overlayGroupedErrors
	m.status = ""
	cmd := m.groupedErrs.open(m)
	m.propagateSize()
	return cmd
}

// openDeleteOverlay opens the delete confirmation for the active target: the
// open detail resource when on the detail screen, else the selected list row. It
// is a no-op (overlay stays closed) when there is no target.
func (m *model) openDeleteOverlay() tea.Cmd {
	targets := m.mutate.SelectedDeleteTargets(m)
	if len(targets) == 0 {
		return nil
	}
	return m.mutate.BeginDeleteConfirmation(m, targets)
}

// activeResourceID resolves the identifier a list-or-detail action should
// target: the open detail resource on the detail screen, otherwise the selected
// list row.
func (m *model) activeResourceID() string {
	return m.activeResourceRef().Identifier
}

// copyActiveIdentifier copies the active row's identifier to the system
// clipboard via OSC 52 (tea.SetClipboard) and sets a status confirmation.
// A no-op when no row is selected or open.
func (m *model) copyActiveIdentifier() tea.Cmd {
	id := m.activeResourceID()
	if id == "" {
		return nil
	}
	m.status = "copied " + id
	return tea.SetClipboard(id)
}

func (m *model) activeResourceRef() resourceRef {
	if m.state == screenResourceDetail {
		return m.browse.Detail.Ref(m.browseScope())
	}
	return m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
}

// prewarmTypeInfoCmd best-effort populates the type-description cache for the
// current type when it isn't cached yet, so the column picker / create / edit are
// instant later and any type the user browses is remembered on disk.
func (m *model) prewarmTypeInfoCmd() tea.Cmd {
	if m.aws == nil {
		return nil
	}
	if _, ok := m.mutate.Session.SchemaCache[m.schemaKey(m.aws.typeName)]; ok {
		return nil
	}
	return mutate.LoadCreateSchemaCmd(m.schemaDescriber(), m.typeStore, m.aws.typeName, m.browseScopeKey())
}

// reloadResourceList re-pages the current (scope, type) from page 1, used by the
// list 'r' refresh and after a successful create/delete/update.
func (m *model) reloadResourceList() tea.Cmd {
	// Abandon an in-flight CREATE's editor session, but deliberately not an
	// in-flight edit session; scope/type changes clear both in startResourceList.
	m.mutate.ClearCreateSession()
	delete(m.browse.Session.ListCache, m.listKey(m.aws.typeName))
	m.gen++
	m.resetFetch()
	m.browse.List.ScopeFallback = m.browseScope()
	m.browse.List.Reset()
	m.browse.List.ShowGroupOrigins = m.activeGroupScopeID != ""
	m.groupBrowse.listingErrors = nil
	m.spinnerActive = true
	if m.activeGroupScopeID != "" {
		return tea.Batch(m.spinner.Tick, m.loadGroupResourcePages(nil))
	}
	return tea.Batch(m.spinner.Tick, browse.LoadPage(m.resourceLister(), m.gen, m.aws.typeName, m.browseScope(), nil, m.browse.Session.FetchCfg.PageSize))
}

// applyColumns commits a column selection: it updates the live table columns,
// persists the choice for the resource type, re-renders rows from cached detail,
// ensures any newly-needed details are fetched, and closes the picker.
func (m *model) applyColumns(cols []string) tea.Cmd {
	liveCols := slices.Clone(cols)
	savedCols := slices.Clone(cols)
	if m.activeGroupScopeID != "" {
		liveCols = browse.WithMetadataColumns(cols)
		savedCols = browse.PropertyColumns(cols)
	}
	m.browse.List.Cols = liveCols
	m.browse.List.ColumnOffset = 0
	view := m.cfg.View(m.aws.typeName)
	view.Columns = savedCols
	m.cfg.SetView(m.aws.typeName, view)
	m.persistConfig()
	m.classifyPrefetch()
	m.browse.List.RebuildAllRows(m)
	m.closeOverlay()
	return m.browse.List.EnsureDetails(m)
}

// persistSortColumn stores the list's local sort ("Column:asc"/"Column:desc",
// "" clears) in the active type's view definition.
func (m *model) persistSortColumn(sort string) {
	view := m.cfg.View(m.aws.typeName)
	view.SortColumn = sort
	m.cfg.SetView(m.aws.typeName, view)
	m.persistConfig()
}

// schemaKey identifies a (scope, type) pair for the session schema cache.
func (m *model) schemaKey(typeName string) string {
	return schemaKeyForScope(m.browseScope(), typeName)
}

func schemaKeyForScope(scope browseScope, typeName string) string {
	return browse.SchemaKeyFor(scope, typeName)
}

// listKey identifies a (scope, type) pair for the session list-row cache. It
// includes the scope so a context switch never hits foreign cached rows.
func (m *model) listKey(typeName string) string {
	return browse.ListKeyFor(m.browseScope(), typeName)
}

// shouldPrefetchDetails reports whether the browser should run its background
// GetResource detail prefetch for typeName.
func (m *model) shouldPrefetchDetails(typeName string) bool {
	return m.browse.Session.ShouldPrefetchDetails(typeName)
}

// classifyPrefetch derives whether the current type needs detail prefetch from a
// representative ListResources row plus the selected columns.
func (m *model) classifyPrefetch() {
	if m.browse.Session.Prefetch == nil || m.aws == nil {
		return
	}
	raw, ok := m.browse.List.RepresentativeRow()
	if !ok {
		return
	}
	_ = m.browse.Session.Prefetch.Set(m.aws.typeName, browse.PrefetchNeeded(raw, m.browse.List.Cols))
}

// observedColumns is the union of top-level property names seen across the
// detail data already fetched for the current type, sorted.
func (m *model) observedColumns() []string {
	if m.fetch == nil {
		return nil
	}
	return m.fetch.ObservedColumns(m.browseScopeKey(), m.aws.typeName)
}

func (m *model) closeOverlay() {
	m.setOverlay(overlayNone)
	m.spinnerActive = false
	// Fully closing the overlay layer abandons any peek chain: a late
	// peekDetailReadyMsg then finds no matching token and is dropped.
	m.peeks = nil
}

// applyType sets the active resource type on the session and persists it.
func (m *model) applyType(typeName string) {
	m.aws.setType(typeName)
	if m.activeRegionScope != nil {
		m.persistActiveScope(config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(m.activeRegionScope.ID())}, typeName)
		return
	}
	if m.activeGroupScopeID != "" {
		m.persistActiveScope(config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(m.activeGroupScopeID)}, typeName)
		return
	}
}

// resetFetch starts a new fetcher generation for the current scope/type and
// wires both detail lanes.
func (m *model) resetFetch() {
	if debug {
		log.Printf("a1s: fetch stats before reset: %+v", m.fetch.Stats())
	}
	if m.activeGroupScopeID != "" {
		m.fetch.Reset(m.gen, nil, m.browseScopeKey(), m.aws.typeName)
		m.fetch.SetPriorityGetter(nil)
		return
	}
	m.fetch.Reset(m.gen, m.detailGetter(), m.browseScopeKey(), m.aws.typeName)
	m.fetch.SetPriorityGetter(m.priorityDetailGetter())
}

// startResourceList resets and enters the resource table for the current scope.
func (m *model) startResourceList() tea.Cmd {
	m.mutate.ClearCreateSession()
	m.mutate.ClearEditSession()
	m.overlay = overlayNone
	m.state = screenResourceList
	m.status = ""
	m.gen++
	m.resetFetch()
	m.groupBrowse.listingErrors = nil
	m.browse.List.Cols = m.columnsForActiveScope(m.aws.typeName)
	// Restore the persisted local sort AFTER Cols: SetSavedSort validates the
	// saved column against the current selection.
	m.browse.List.SetSavedSort(m.cfg.View(m.aws.typeName).SortColumn)
	m.browse.List.ScopeFallback = m.browseScope()
	m.browse.List.FilterQuery = ""
	m.browse.List.ShowGroupOrigins = m.activeGroupScopeID != ""
	m.browse.List.Tbl.ClearMarks()
	prewarm := m.prewarmTypeInfoCmd()

	if entry, ok := m.browse.Session.ListCache[m.listKey(m.aws.typeName)]; ok {
		cmd := m.browse.List.Restore(m, entry)
		m.propagateSize()
		m.spinnerActive = !m.fetch.Idle()
		return tea.Batch(cmd, prewarm)
	}

	m.browse.List.Reset()
	m.propagateSize()
	m.spinnerActive = true
	if m.activeGroupScopeID != "" {
		return tea.Batch(m.spinner.Tick, prewarm, m.loadGroupResourcePages(nil))
	}
	return tea.Batch(m.spinner.Tick, prewarm, browse.LoadPage(m.resourceLister(), m.gen, m.aws.typeName, m.browseScope(), nil, m.browse.Session.FetchCfg.PageSize))
}

// refreshDetail re-fetches the single resource currently shown in the detail
// view, bypassing the cache.
func (m *model) refreshDetail() tea.Cmd {
	return m.browse.Detail.Refresh(m)
}

// defaultColumns is the column selection used for a resource type the user
// hasn't customised yet. Arn is deliberately not a default — it is long,
// repetitive table noise — but stays available through the column picker.
var defaultColumns = []string{"Tags"}

// columnsForType returns the persisted ordered column selection for a resource
// type's view, or defaultColumns when none is saved.
func (m *model) columnsForType(typeName string) []string {
	src := defaultColumns
	if saved := m.cfg.View(typeName).Columns; len(saved) > 0 {
		src = saved
	}
	return slices.Clone(src)
}

// columnsForActiveScope returns the selected columns for the active scope. Group
// browsing always surfaces origin metadata as real columns; single RegionScope
// browsing can opt into those same columns through the column picker.
func (m *model) columnsForActiveScope(typeName string) []string {
	cols := m.columnsForType(typeName)
	if m.activeGroupScopeID == "" {
		return cols
	}
	return browse.WithMetadataColumns(cols)
}

func (m *model) persistConfig() {
	if m.store == nil {
		return
	}
	_ = m.store.SaveConfig(m.cfg)
}

// updateCreds mutates the cluster's credentials and persists them in one
// step (Component.UpdateCreds carries the clone/rollback).
func (m *model) updateCreds(mutate func(*config.Creds)) error {
	return m.contexts.UpdateCreds(m, mutate)
}

const bodyBorderHeight = 2

// bodyHeight is the room available inside the shell body border for the active
// screen/controller content.
func (m *model) bodyHeight() int {
	h := m.height - tuishell.HeaderHeight - tuishell.FooterHeight - bodyBorderHeight
	if m.commandPromptVisible() {
		h -= 3
	}
	if h < 1 {
		return 1
	}
	return h
}

func (m *model) bodyWidth() int {
	w := m.width - 2
	if w < 1 {
		return 1
	}
	return w
}

// propagateSize pushes the current body dimensions into every screen and overlay
// component.
func (m *model) propagateSize() {
	w, h := m.bodyWidth(), m.bodyHeight()
	if w == 0 {
		return
	}
	seen := make(map[screenController]struct{}, len(screenRegistry)+len(overlayRegistry))
	size := func(c screenController) {
		if _, ok := seen[c]; ok {
			return
		}
		seen[c] = struct{}{}
		c.setSize(w, h)
	}
	for _, e := range screenRegistry {
		size(e.get(m))
	}
	for _, e := range overlayRegistry {
		size(e.get(m))
	}
}

// setScreen and setOverlay are transition micro-rituals: EXACTLY the
// assignment plus propagateSize, nothing else. Status text, spinner state,
// and follow-up commands stay at the call sites — a richer parameterized
// transition helper was evaluated (2026-06) and rejected as hiding
// flow-specific semantics. Sites where size must propagate only after some
// other mutation (e.g. startResourceList seeds the list table first, the
// column picker and grouped-errors overlays seed their components first)
// keep their inline writes deliberately.
func (m *model) setScreen(s screen) {
	m.state = s
	m.propagateSize()
}

func (m *model) setOverlay(o overlayKind) {
	m.overlay = o
	m.propagateSize()
}

// goBack handles esc: close an overlay, clear a filter, or step back a screen.
func (m *model) goBack() tea.Cmd {
	if m.overlay != overlayNone {
		m.closeOverlay()
		return nil
	}
	if e, ok := screenRegistry[m.state]; ok && e.back != nil {
		return e.back(m)
	}
	return nil
}

// beginPrefetchAll is the prefetch-all key entry: close any open overlay
// (conditionally — an overlay-free press must not touch the spinner), then
// hand to the mutate cluster.
func (m *model) beginPrefetchAll() tea.Cmd {
	if m.overlay != overlayNone {
		m.closeOverlay()
	}
	return m.mutate.BeginPrefetchAll(m)
}
