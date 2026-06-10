package main

import (
	"fmt"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// resourceListScreen shows a lazily-paginated table of ListResources results.
// Detail (GetResource) data streams in via the fetcher and patches cells in
// place; cols selects which property or metadata columns show, in order.
type resourceListScreen struct {
	tbl       tableview.Model[resourceRef]
	ids       []string
	scopes    []browseScope // parallel to ids/listProps; row origin for grouped/v2 browsing
	listProps []string      // raw ListResources Properties JSON, parallel to ids/rows
	rows      []table.Row
	idIndex   map[string]int      // identifier -> first row index convenience index
	refIndex  map[resourceRef]int // resource origin+identifier -> row index, for out-of-order detail patching
	cols      []string            // ordered selected property/metadata columns
	// scopeFallback is the browse scope used for row keys when a table resize
	// needs to recompute visible keys without a root model pointer.
	scopeFallback browseScope
	filterQuery   string
	// showGroupOrigins records grouped-listing mode for workflows and exports.
	// Origin values render through selected metadata columns, not a table prefix.
	showGroupOrigins bool
	nextToken        *string
	loading          bool
	fillAll          bool
	columnOffset     int
	// err holds a page-load failure rendered in-body (in place of the table) rather
	// than only the global footer status, so a failed ListResources page is visible
	// where the data would be. Set by the root resourcesPageErrMsg handler (under
	// its gen guard) and cleared on a successful page / reset / restore.
	err    string
	width  int // table column-width math (columns())
	height int // body height, to gate the reserved status line at tiny sizes
}

func newResourceListScreen() resourceListScreen {
	t := table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles()))
	return resourceListScreen{tbl: tableview.New[resourceRef](t), idIndex: make(map[string]int), refIndex: make(map[resourceRef]int)}
}

// reset clears all state for a fresh resource type / scope. cols is preserved by
// the caller (startResourceList seeds it before reset is relevant to columns).
func (s *resourceListScreen) reset() {
	s.ids = nil
	s.scopes = nil
	s.listProps = nil
	s.rows = nil
	s.idIndex = make(map[string]int)
	s.refIndex = make(map[resourceRef]int)
	s.tbl.ClearMarks()
	s.nextToken = nil
	s.loading = true
	s.fillAll = false
	s.columnOffset = 0
	s.filterQuery = ""
	s.err = "" // a fresh load (refresh / new type) clears any prior page error
	s.tbl.SetRows(nil)
	s.tbl.SetCursor(0)
}

func (s *resourceListScreen) setSize(w, h int) {
	s.width = w
	s.height = h
	s.tbl.SetWidth(w)
	// Reserve one line for the pagination status line rendered in view(), the
	// same way the detail screen reserves a line for its identifier header, so the
	// body's real height stays honest (table + status == h) and never overflows
	// the AltScreen frame. But a bubbles table never renders in fewer than 2 lines
	// (a header line + its viewport, which collapses to empty at height 1), so at
	// h<=2 there is no room for the status line — reserving one there would push
	// the table to 2 lines + 1 status = 3 > h and shove the footer off-frame.
	// statusVisible() gates view() to match: status only when h>2.
	tblH := h
	if s.statusVisible() {
		tblH = h - 1
	}
	if tblH < 1 {
		tblH = 1
	}
	s.tbl.SetHeight(tblH)
	s.setVisibleTable()
}

// statusVisible reports whether the body has room for the reserved status line.
// Below the table's 2-line floor there is no room (see setSize).
func (s *resourceListScreen) statusVisible() bool {
	return s.height > 2
}

// columns computes column widths from the current width + selected columns.
func (s *resourceListScreen) columns() []table.Column {
	return s.columnWindow().columns
}

// selectedID returns the identifier of the row under the cursor, or "" when the
// list is empty or the cursor is out of range. Used to seed the per-resource
// action overlay; the same cursor→id resolution the enter handler uses to open
// the detail view.
func (s *resourceListScreen) selectedID() string {
	return s.selectedRef(nil).Identifier
}

func (s *resourceListScreen) selectedRef(m *model) resourceRef {
	ref, ok := s.tbl.SelectedKey()
	if !ok || ref.Identifier == "" {
		return resourceRef{}
	}
	return ref.WithScopeFallback(s.scopeAt(m, -1))
}

// openDetail transitions to the resource-detail view for identifier id. It is
// the single entry point shared by the list's enter handler and the action
// overlay's "View detail" item, so both open a resource identically: reuse the
// prefetched detail when the fetcher already has it (a cached empty string is a
// legitimate hit — the resource had no properties — so we key off ok, not
// emptiness), else route a fetch through the priority lane so the resource the
// user just opened jumps ahead of background page-filling prefetches. Mirrors
// refreshDetail.
func (s *resourceListScreen) openDetail(m *model, id string) tea.Cmd {
	return s.openDetailRef(m, resourceRef{Scope: m.browseScope(), Identifier: id})
}

func (s *resourceListScreen) openDetailRef(m *model, ref resourceRef) tea.Cmd {
	ref = ref.WithScopeFallback(m.browseScope())
	m.state = screenResourceDetail
	m.status = ""
	m.browse.Detail.ResetRef(ref)
	m.propagateSize()
	if m.fetch != nil {
		if raw, ok := m.fetch.Cached(ref.Scope.CacheKey(), m.aws.typeName, ref.Identifier); ok {
			m.browse.Detail.ShowRef(ref, props.PropertiesToYAML(raw))
			return nil
		}
		req, err := m.detailRequestForRef(ref, true)
		if err != nil {
			m.browse.Detail.ShowErrorRef(ref, err)
			return nil
		}
		m.fetch.EnqueueDetailRequestPriority(req)
		m.spinnerActive = true
		return m.spinner.Tick
	}
	return nil
}

// statusLine summarises pagination progress on the line reserved under the
// table. It is a pure function of screen state (no spinner/clock), so it stays
// golden-testable, and is clamped to one width-bounded line so it can never
// inflate the body height. The empty-result note is left to the footer status
// bar (set by the page handler), so this returns blank in that case.
func (s *resourceListScreen) statusLine(m *model) string {
	n := len(s.ids)
	var txt string
	switch {
	case s.loading && n == 0:
		txt = "loading…"
	case s.nextToken != nil && s.loading:
		txt = fmt.Sprintf("%d loaded · fetching more…", n)
	case s.nextToken != nil:
		txt = fmt.Sprintf("%d loaded · more below (↓)", n)
	case n == 0:
		txt = ""
	default:
		// No next page: the count is the full total. The absence of a "more"
		// hint is itself the "fully loaded" signal.
		txt = fmt.Sprintf("%d loaded", n)
	}
	if marks := s.markCount(); marks > 0 {
		if txt == "" {
			txt = fmt.Sprintf("%d marked", marks)
		} else {
			txt = fmt.Sprintf("%s · %d marked", txt, marks)
		}
	}
	if errs := m.groupListingErrorCount(); errs > 0 {
		if txt == "" {
			txt = fmt.Sprintf("%d errors", errs)
		} else {
			txt = fmt.Sprintf("%s · %d errors", txt, errs)
		}
	}
	if s.filterActive() && n > 0 {
		shown := len(s.filteredRowIndexes(s.columnWindow(), s.rows))
		if txt == "" {
			txt = fmt.Sprintf("%d shown of %d loaded", shown, n)
		} else {
			txt = fmt.Sprintf("%s · %d shown", txt, shown)
		}
	}
	style := dimStyle
	if s.width > 0 {
		style = style.MaxWidth(s.width)
	}
	return style.Render(txt)
}

func (s *resourceListScreen) update(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case resourcesPageMsg:
		return s.handleResourcesPage(m, msg)

	case tea.KeyPressMsg:
		// Refresh is matched through the (config-overridable) keymap so a
		// rebound key actually fires; enter/esc stay literal because they're
		// owned by the table/back navigation, not the rebindable action set.
		if key.Matches(msg, m.keys.Refresh) {
			// Refresh: new generation and reload from page 1. The gen bump makes any
			// page-fill still in flight from the prior generation stale, so its
			// resourcesPageMsg is dropped by the gen guard rather than appended onto
			// the freshly-reset rows; fetch.Reset cancels in-flight detail fetches +
			// clears failed; this type's session list-cache entry is dropped first so
			// refresh genuinely re-pages. Shared verbatim with the post-mutation
			// refresh (a successful create/delete reuses the same path).
			return m.reloadResourceList()
		}
		if resourcePanLeftKey(msg) {
			s.panColumns(m, -1)
			return nil
		}
		if resourcePanRightKey(msg) {
			s.panColumns(m, 1)
			return nil
		}
		if resourceMarkRangeKey(msg) {
			s.markRangeToCursor(m)
			return nil
		}
		if resourceClearMarksKey(msg) {
			s.clearMarks(m)
			return nil
		}
		if resourceToggleMarkKey(msg) {
			s.toggleCurrentMark(m)
			return nil
		}
		switch msg.String() {
		case "enter":
			ref := s.selectedRef(m)
			if ref.Identifier == "" {
				return nil
			}
			return s.openDetailRef(m, ref)
		case "y":
			ref := s.selectedRef(m)
			if ref.Identifier == "" {
				return nil
			}
			return s.openDetailRef(m, ref)
		case "esc":
			return m.goBack()
		}
	}

	cmd := s.tbl.Update(msg)

	// As the cursor moves: keep the detail window around it populated, and top up
	// the row buffer so it stays ~prefetchAhead rows ahead of the cursor.
	detailCmd := s.ensureDetails(m)
	more := s.maybeFillPages(m)
	return tea.Batch(cmd, detailCmd, more)
}

func resourceToggleMarkKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	if key.Mod != 0 {
		return false
	}
	return key.Code == tea.KeySpace || msg.String() == "space" || msg.String() == " "
}

func resourceMarkRangeKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return key.Code == tea.KeySpace && key.Mod == tea.ModCtrl
}

func resourceClearMarksKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return key.Code == '\\' && key.Mod == tea.ModCtrl
}

func resourcePanLeftKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return msg.String() == "h" || (key.Code == tea.KeyLeft && key.Mod == 0)
}

func resourcePanRightKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return msg.String() == "l" || (key.Code == tea.KeyRight && key.Mod == 0)
}

// helpBindings is the full live browser set for compatibility. helpLayout splits
// it into header actions and footer navigation/mark help for rendering.
func (s *resourceListScreen) helpBindings(m *model) []key.Binding {
	bindings := []key.Binding{
		m.keys.Up, m.keys.Down, m.keys.Select, m.keys.Back,
		m.keys.Filter, m.keys.Refresh, m.keys.Columns, m.keys.Actions,
		m.keys.Prefetch, m.keys.Save,
		m.keys.Create, m.keys.Edit, m.keys.Delete,
		appkeys.ResourceYAML,
	}
	if m.groupListingErrorCount() > 0 {
		bindings = append(bindings, m.keys.Errors)
	}
	return bindings
}

func (s *resourceListScreen) helpLayout(m *model) helpLayout {
	header := []key.Binding{m.keys.Refresh, m.keys.Columns}
	if m.groupListingErrorCount() > 0 {
		header = append(header, m.keys.Errors)
	}
	header = append(header,
		m.keys.Prefetch,
		m.keys.Save,
		m.keys.Create,
		m.keys.Edit,
		m.keys.Delete,
	)
	if m.groupListingErrorCount() == 0 {
		header = append(header, appkeys.ResourceYAML)
	}
	return helpLayout{
		Header: header,
		Footer: []key.Binding{
			appkeys.ResourceScroll, m.keys.Select, m.keys.Back, m.keys.Filter,
			appkeys.ListFilter,
			appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks,
		},
	}
}

func (s *resourceListScreen) view(m *model) string {
	if s.err != "" {
		// A page load failed: render the error in-body (where the table would be),
		// mirroring resourceDetailScreen.showError, instead of relying only on the
		// global footer status. The body height is the frame's reserved room
		// (header + body + footer == height); a short error string simply doesn't
		// fill it, exactly as the table's collapsed viewport doesn't either.
		return errStyle.Render("⚠ could not load resources:\n\n" + s.err)
	}
	if !s.statusVisible() {
		// No room for the reserved status line (tiny terminal); the table alone
		// fills the body. setSize gave the table the full height in this case.
		return s.tbl.View()
	}
	return lipgloss.JoinVertical(lipgloss.Left, s.tbl.View(), s.statusLine(m))
}
