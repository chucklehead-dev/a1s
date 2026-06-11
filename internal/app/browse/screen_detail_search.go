package browse

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The detail view's inline `/` search: a case-insensitive substring search
// over the text shown in the viewport. `/` opens the bar and focuses the
// query input; every edit re-runs the search live and jumps to the first
// match. Enter commits the query (n/N then step through matches); esc while
// typing — or on a committed search — clears the whole thing. Highlight
// rendering and match scrolling reuse the viewport's own highlight support
// (SetHighlights / HighlightNext / HighlightPrevious); the screen keeps its
// `current` counter in lockstep by always starting from the top of the
// document (refreshSearch's GotoTop pins the viewport's nearest-match pick
// to index 0).
type detailSearch struct {
	active bool // bar visible; n/N live; esc clears
	typing bool // input focused: keys edit the query
	query  string
	// matches holds the byte-offset [start,end) ranges into DetailScreen.content,
	// ascending — the shape viewport.SetHighlights consumes. current indexes it.
	matches [][]int
	current int
}

// SearchFocused reports whether the search input is capturing text entry, so
// the app can suppress global single-char hotkeys while typing (the
// textEntryFocused contract).
func (s *DetailScreen) SearchFocused() bool { return s.search.typing }

// SearchActive reports whether the search bar is open (typing or committed).
func (s *DetailScreen) SearchActive() bool { return s.search.active }

// SearchMatches returns the number of matches for the current query.
func (s *DetailScreen) SearchMatches() int { return len(s.search.matches) }

func (s *DetailScreen) openSearch(h Host) {
	s.search = detailSearch{active: true, typing: true}
	s.refreshSearch(h)
	s.layout() // the bar takes a viewport line
}

func (s *DetailScreen) clearSearch() {
	wasActive := s.search.active
	s.search = detailSearch{}
	if wasActive {
		s.vp.ClearHighlights()
		s.layout() // give the bar's line back to the viewport
	}
}

// updateSearchInput owns keys while the query input is focused.
func (s *DetailScreen) updateSearchInput(h Host, msg tea.KeyPressMsg) {
	switch msg.String() {
	case "esc":
		s.clearSearch()
		return
	case "enter":
		s.search.typing = false
		return
	case "backspace":
		if s.search.query == "" {
			return
		}
		runes := []rune(s.search.query)
		s.search.query = string(runes[:len(runes)-1])
		s.refreshSearch(h)
		return
	}
	if key := msg.Key(); key.Mod == 0 && msg.Text != "" {
		s.search.query += msg.Text
		s.refreshSearch(h)
	}
}

// refreshSearch recomputes matches for the current query and re-arms the
// viewport highlights. GotoTop before SetHighlights pins the viewport's
// nearest-match selection to the first match, keeping the bar's x/y counter
// in lockstep with the viewport's internal highlight cursor.
func (s *DetailScreen) refreshSearch(h Host) {
	styles := h.Session().Styles
	s.vp.HighlightStyle = styles.FilterBadge
	s.vp.SelectedHighlightStyle = styles.FilterBadge.Reverse(true)
	s.search.matches = searchMatches(s.content, s.search.query)
	s.search.current = 0
	if len(s.search.matches) == 0 {
		s.vp.ClearHighlights()
		return
	}
	s.vp.GotoTop()
	s.vp.SetHighlights(s.search.matches)
}

// moveMatch steps the committed search to the next/previous match, wrapping
// at either end. The viewport scrolls the selected match into view.
func (s *DetailScreen) moveMatch(delta int) {
	n := len(s.search.matches)
	if n == 0 {
		return
	}
	s.search.current = ((s.search.current+delta)%n + n) % n
	if delta > 0 {
		s.vp.HighlightNext()
	} else {
		s.vp.HighlightPrevious()
	}
}

func (s *DetailScreen) searchBar(h Host) string {
	cursor := ""
	if s.search.typing {
		cursor = "_"
	}
	bar := "🔎/ " + s.search.query + cursor
	if status := s.searchStatus(); status != "" {
		bar += "  " + h.Session().Styles.Dim.Render("["+status+"]")
	}
	if s.width > 0 {
		return lipgloss.NewStyle().MaxWidth(s.width).Render(bar)
	}
	return bar
}

// searchStatus is the bar's match counter: empty while there is no query,
// "no matches" when the query misses, else current/total.
func (s *DetailScreen) searchStatus() string {
	switch {
	case s.search.query == "":
		return ""
	case len(s.search.matches) == 0:
		return "no matches"
	default:
		return fmt.Sprintf("%d/%d", s.search.current+1, len(s.search.matches))
	}
}

// searchMatches returns the ascending, non-overlapping byte-offset ranges of
// case-insensitive occurrences of query in content — the shape
// viewport.SetHighlights consumes. When lowercasing shifts byte offsets
// (rare unicode case pairs), it falls back to a case-sensitive search so the
// highlight ranges can never misalign with the content.
func searchMatches(content, query string) [][]int {
	if query == "" {
		return nil
	}
	haystack := strings.ToLower(content)
	needle := strings.ToLower(query)
	if len(haystack) != len(content) {
		haystack = content
		needle = query
	}
	var out [][]int
	for off := 0; ; {
		i := strings.Index(haystack[off:], needle)
		if i < 0 {
			return out
		}
		start := off + i
		out = append(out, []int{start, start + len(needle)})
		off = start + len(needle)
	}
}
