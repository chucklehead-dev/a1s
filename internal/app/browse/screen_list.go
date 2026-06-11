package browse

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// ListScreen shows a lazily-paginated table of ListResources results.
// Detail (GetResource) data streams in via the fetcher and patches cells in
// place; cols selects which property or metadata columns show, in order.
type ListScreen struct {
	Tbl       tableview.Model[Ref]
	IDs       []string
	Scopes    []Scope  // parallel to ids/listProps; row origin for grouped/v2 browsing
	ListProps []string // raw ListResources Properties JSON, parallel to ids/rows
	Rows      []table.Row
	IDIndex   map[string]int // identifier -> first row index convenience index
	RefIndex  map[Ref]int    // resource origin+identifier -> row index, for out-of-order detail patching
	Cols      []string       // ordered selected property/metadata columns
	// ScopeFallback is the browse scope used for row keys when a table resize
	// needs to recompute visible keys without a live Host.
	ScopeFallback Scope
	FilterQuery   string
	// SortColumn/SortDesc hold the local row sort ("" = arrival order); see
	// list_sort.go. Persisted as the view definition's sortColumn through
	// Host.SaveSort and re-seeded by SetSavedSort on view open. Deliberately
	// not cleared by Reset so a refresh keeps the active sort.
	SortColumn string
	SortDesc   bool
	// ShowGroupOrigins records grouped-listing mode for workflows and exports.
	// Origin values render through selected metadata columns, not a table prefix.
	ShowGroupOrigins bool
	NextToken        *string
	Loading          bool
	FillAll          bool
	ColumnOffset     int
	// Err holds a page-load failure rendered in-body (in place of the table) rather
	// than only the global footer status, so a failed ListResources page is visible
	// where the data would be. Set by the root PageErrMsg handler (under
	// its gen guard) and cleared on a successful page / reset / restore.
	Err string
	// StaleIDs holds the row identifiers known to be stale because at least one
	// WatchEventsMsg event referenced them. Cleared by Reset (refresh) and by
	// ClearStale. The mark gutter already exists for row selection; staleness
	// renders as a dim "·" appended to the identifier cell so it survives
	// narrow widths and does not consume a second gutter column.
	StaleIDs map[string]bool
	width    int // table column-width math (columns())
	height   int // body height, to gate the reserved status line at tiny sizes
}

func NewListScreen() ListScreen {
	t := table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles()))
	return ListScreen{Tbl: tableview.New[Ref](t), IDIndex: make(map[string]int), RefIndex: make(map[Ref]int)}
}

// reset clears all state for a fresh resource type / scope. cols is preserved by
// the caller (startResourceList seeds it before reset is relevant to columns).
func (s *ListScreen) Reset() {
	s.IDs = nil
	s.Scopes = nil
	s.ListProps = nil
	s.Rows = nil
	s.IDIndex = make(map[string]int)
	s.RefIndex = make(map[Ref]int)
	s.Tbl.ClearMarks()
	s.NextToken = nil
	s.Loading = true
	s.FillAll = false
	s.ColumnOffset = 0
	s.FilterQuery = ""
	s.Err = "" // a fresh load (refresh / new type) clears any prior page error
	s.StaleIDs = nil
	s.Tbl.SetRows(nil)
	s.Tbl.SetCursor(0)
}

// MarkStale records a set of row identifiers as having changed upstream (a
// WatchEventsMsg matched them). Triggers a full row rebuild so the staleness
// marker renders immediately. No-op when ids is empty or nil.
func (s *ListScreen) MarkStale(h Host, ids []string) {
	if len(ids) == 0 {
		return
	}
	if s.StaleIDs == nil {
		s.StaleIDs = make(map[string]bool, len(ids))
	}
	for _, id := range ids {
		s.StaleIDs[id] = true
	}
	s.RebuildAllRows(h)
}

// ClearStale removes all staleness markers and triggers a row rebuild.
// Called on refresh (full reload makes markers moot) and on scope/type switch.
func (s *ListScreen) ClearStale(h Host) {
	if len(s.StaleIDs) == 0 {
		return
	}
	s.StaleIDs = nil
	s.RebuildAllRows(h)
}

// StaleCount is the number of loaded rows that carry a staleness marker.
func (s *ListScreen) StaleCount() int { return len(s.StaleIDs) }

func (s *ListScreen) SetSize(w, h int) {
	s.width = w
	s.height = h
	s.Tbl.SetWidth(w)
	// Reserve one line for the pagination status line rendered in view(), the
	// same way the detail screen reserves a line for its identifier header, so the
	// body's real height stays honest (table + status == h) and never overflows
	// the AltScreen frame. But a bubbles table never renders in fewer than 2 lines
	// (a header line + its viewport, which collapses to empty at height 1), so at
	// h<=2 there is no room for the status line — reserving one there would push
	// the table to 2 lines + 1 status = 3 > h and shove the footer off-frame.
	// statusVisible() gates view() to match: status only when h>2.
	tblH := h
	if s.StatusVisible() {
		tblH = h - 1
	}
	if tblH < 1 {
		tblH = 1
	}
	s.Tbl.SetHeight(tblH)
	s.setVisibleTable()
}

// StatusVisible reports whether the body has room for the reserved status line.
// Below the table's 2-line floor there is no room (see setSize).
func (s *ListScreen) StatusVisible() bool {
	return s.height > 2
}

// columns computes column widths from the current width + selected columns.
func (s *ListScreen) VisibleColumns() []table.Column {
	return s.columnWindow().columns
}

// selectedID returns the identifier of the row under the cursor, or "" when the
// list is empty or the cursor is out of range. Used to seed the per-resource
// action overlay; the same cursor→id resolution the enter handler uses to open
// the detail view.
func (s *ListScreen) SelectedID() string {
	return s.SelectedRef(nil).Identifier
}

func (s *ListScreen) SelectedRef(h Host) Ref {
	ref, ok := s.Tbl.SelectedKey()
	if !ok || ref.Identifier == "" {
		return Ref{}
	}
	return ref.WithScopeFallback(s.ScopeAt(h, -1))
}

// openDetail transitions to the resource-detail view for identifier id. It is
// the single entry point shared by the list's enter handler and the action
// overlay's "View detail" item, so both open a resource identically: reuse the
// prefetched detail when the fetcher already has it (a cached empty string is a
// legitimate hit — the resource had no properties — so we key off ok, not
// emptiness), else route a fetch through the priority lane so the resource the
// user just opened jumps ahead of background page-filling prefetches. Mirrors
// refreshDetail.
// OpenDetail transitions to the resource-detail view for ref. It is the
// single entry point shared by the list's enter handler and external callers,
// so every path opens a resource identically: reuse the prefetched detail when
// the fetcher already has it (a cached empty string is a legitimate hit — the
// resource had no properties — so we key off ok, not emptiness), else route a
// fetch through the priority lane so the resource the user just opened jumps
// ahead of background page-filling prefetches. Mirrors DetailScreen.Refresh.
func (c *Component) OpenDetail(h Host, ref Ref) tea.Cmd {
	snap := h.Snapshot()
	ref = ref.WithScopeFallback(snap.Scope)
	c.Detail.ResetRef(ref)
	h.Navigate(SurfaceDetail)
	sess := h.Session()
	if sess.Fetch != nil {
		if raw, ok := sess.Fetch.Cached(ref.Scope.CacheKey(), snap.TypeName, ref.Identifier); ok {
			c.Detail.ShowJSONRef(ref, raw)
			return nil
		}
		req, err := h.DetailRequest(ref, true)
		if err != nil {
			c.Detail.ShowErrorRef(ref, err)
			return nil
		}
		sess.Fetch.EnqueueDetailRequestPriority(req)
		return h.SetBusy(true)
	}
	return nil
}

// statusLine summarises pagination progress on the line reserved under the
// table. It is a pure function of screen state (no spinner/clock), so it stays
// golden-testable, and is clamped to one width-bounded line so it can never
// inflate the body height. The empty-result note is left to the footer status
// bar (set by the page handler), so this returns blank in that case.
func (s *ListScreen) StatusLine(h Host) string {
	n := len(s.IDs)
	var txt string
	switch {
	case s.Loading && n == 0:
		txt = "loading…"
	case s.NextToken != nil && s.Loading:
		txt = fmt.Sprintf("%d loaded · fetching more…", n)
	case s.NextToken != nil:
		txt = fmt.Sprintf("%d loaded · more below (↓)", n)
	case n == 0:
		txt = ""
	default:
		// No next page: the count is the full total. The absence of a "more"
		// hint is itself the "fully loaded" signal.
		txt = fmt.Sprintf("%d loaded", n)
	}
	if marks := s.MarkCount(); marks > 0 {
		if txt == "" {
			txt = fmt.Sprintf("%d marked", marks)
		} else {
			txt = fmt.Sprintf("%s · %d marked", txt, marks)
		}
	}
	if stale := s.StaleCount(); stale > 0 {
		notice := fmt.Sprintf("%d rows changed upstream", stale)
		if txt == "" {
			txt = notice
		} else {
			txt = txt + " · " + notice
		}
	}
	if errs := h.GroupListingErrors(); errs > 0 {
		if txt == "" {
			txt = fmt.Sprintf("%d errors", errs)
		} else {
			txt = fmt.Sprintf("%s · %d errors", txt, errs)
		}
	}
	if s.FilterActive() && n > 0 {
		shown := len(s.filteredRowIndexes(s.columnWindow(), s.Rows))
		if txt == "" {
			txt = fmt.Sprintf("%d shown of %d loaded", shown, n)
		} else {
			txt = fmt.Sprintf("%s · %d shown", txt, shown)
		}
	}
	style := h.Session().Styles.Dim
	if s.width > 0 {
		style = style.MaxWidth(s.width)
	}
	return style.Render(txt)
}

// UpdateList drives the list screen. It lives on Component (not ListScreen)
// because enter/y open the sibling detail screen. Page results are routed by
// the app through ApplyPage, not here.
func (c *Component) UpdateList(h Host, msg tea.Msg) tea.Cmd {
	s := &c.List
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// Refresh is matched through the (config-overridable) keymap so a
		// rebound key actually fires; enter/esc stay literal because they're
		// owned by the table/back navigation, not the rebindable action set.
		if key.Matches(msg, h.Session().Keys.Refresh) {
			// Refresh: new generation and reload from page 1. The gen bump makes any
			// page-fill still in flight from the prior generation stale, so its
			// PageMsg is dropped by the gen guard rather than appended onto
			// the freshly-reset rows; fetch.Reset cancels in-flight detail fetches +
			// clears failed; this type's session list-cache entry is dropped first so
			// refresh genuinely re-pages. Shared verbatim with the post-mutation
			// refresh (a successful create/delete reuses the same path).
			return h.Reload()
		}
		if PanLeftKey(msg) {
			s.panColumns(h, -1)
			return nil
		}
		if PanRightKey(msg) {
			s.panColumns(h, 1)
			return nil
		}
		if MarkRangeKey(msg) {
			s.MarkRangeToCursor(h)
			return nil
		}
		if ClearMarksKey(msg) {
			s.ClearMarks(h)
			return nil
		}
		if ToggleMarkKey(msg) {
			s.ToggleCurrentMark(h)
			return nil
		}
		if pos, ok := SortDigitKey(msg); ok {
			s.CycleSort(h, pos)
			return nil
		}
		switch msg.String() {
		case "enter":
			ref := s.SelectedRef(h)
			if ref.Identifier == "" {
				return nil
			}
			return c.OpenDetail(h, ref)
		case "y":
			ref := s.SelectedRef(h)
			if ref.Identifier == "" {
				return nil
			}
			return c.OpenDetail(h, ref)
		case "esc":
			return h.GoBack()
		}
	}

	cmd := s.Tbl.Update(msg)

	// As the cursor moves: keep the detail window around it populated, and top up
	// the row buffer so it stays ~prefetchAhead rows ahead of the cursor.
	detailCmd := s.EnsureDetails(h)
	more := s.MaybeFillPages(h)
	return tea.Batch(cmd, detailCmd, more)
}

func ToggleMarkKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	if key.Mod != 0 {
		return false
	}
	return key.Code == tea.KeySpace || msg.String() == "space" || msg.String() == " "
}

func MarkRangeKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return key.Code == tea.KeySpace && key.Mod == tea.ModCtrl
}

func ClearMarksKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return key.Code == '\\' && key.Mod == tea.ModCtrl
}

func PanLeftKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return msg.String() == "h" || (key.Code == tea.KeyLeft && key.Mod == 0)
}

func PanRightKey(msg tea.KeyPressMsg) bool {
	key := msg.Key()
	return msg.String() == "l" || (key.Code == tea.KeyRight && key.Mod == 0)
}

// helpBindings is the full live browser set for compatibility. helpLayout splits
// it into header actions and footer navigation/mark help for rendering.
func (s *ListScreen) HelpBindings(h Host) []key.Binding {
	bindings := []key.Binding{
		h.Session().Keys.Up, h.Session().Keys.Down, h.Session().Keys.Select, h.Session().Keys.Back,
		h.Session().Keys.Filter, h.Session().Keys.Refresh, h.Session().Keys.Columns, h.Session().Keys.Actions,
		h.Session().Keys.Prefetch, h.Session().Keys.Save,
		h.Session().Keys.Create, h.Session().Keys.Edit, h.Session().Keys.Delete,
		h.Session().Keys.Copy,
		keys.ResourceYAML, keys.RelatedRefs, keys.RowSort,
	}
	if h.GroupListingErrors() > 0 {
		bindings = append(bindings, h.Session().Keys.Errors)
	}
	return bindings
}

func (s *ListScreen) HelpLayout(h Host) keys.HelpLayout {
	header := []key.Binding{h.Session().Keys.Refresh, h.Session().Keys.Columns}
	if h.GroupListingErrors() > 0 {
		header = append(header, h.Session().Keys.Errors)
	}
	header = append(header,
		h.Session().Keys.Prefetch,
		h.Session().Keys.Save,
		h.Session().Keys.Create,
		h.Session().Keys.Edit,
		h.Session().Keys.Delete,
	)
	if h.GroupListingErrors() == 0 {
		// YAML fills the last header slot (slot 8 of 4×2); Copy and related
		// overflow into full help (? screen), where they remain discoverable.
		header = append(header, keys.ResourceYAML)
	}
	header = append(header, keys.RelatedRefs, h.Session().Keys.Copy)
	return keys.HelpLayout{
		Header: header,
		Footer: []key.Binding{
			keys.ResourceScroll, h.Session().Keys.Select, h.Session().Keys.Back, h.Session().Keys.Filter,
			keys.ListFilter, keys.RowSort,
			keys.RowMark, keys.RowMarkRange, keys.RowClearMarks,
		},
	}
}

func (s *ListScreen) View(h Host) string {
	if s.Err != "" {
		// A page load failed: render the error in-body (where the table would be),
		// mirroring resourceDetailScreen.showError, instead of relying only on the
		// global footer status. The body height is the frame's reserved room
		// (header + body + footer == height); a short error string simply doesn't
		// fill it, exactly as the table's collapsed viewport doesn't either.
		return h.Session().Styles.Err.Render("⚠ could not load resources:\n\n" + s.Err)
	}
	if !s.StatusVisible() {
		// No room for the reserved status line (tiny terminal); the table alone
		// fills the body. setSize gave the table the full height in this case.
		return s.Tbl.View()
	}
	return lipgloss.JoinVertical(lipgloss.Left, s.Tbl.View(), s.StatusLine(h))
}
