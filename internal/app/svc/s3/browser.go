package s3

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"
)

// BrowserScreen is the prefix-aware object table for one bucket. The prefix
// stack is the breadcrumb (derived, never separately stored); the active prefix
// is the last segment joined. Gen stale-guards async list/object results.
type BrowserScreen struct {
	Tbl table.Model

	Bucket     string
	ScopeLabel string

	// prefixStack holds the drilled prefix segments (each ending in "/"). The
	// active prefix is the concatenation; root is the empty stack. Back pops one
	// segment; popping the root closes the surface.
	prefixStack []string

	// entries is the loaded listing for the active prefix (folders first, then
	// objects), already sorted. filter narrows the displayed rows client-side.
	entries   []Entry
	nextToken string
	filter    string
	filtering bool

	// marked is the set of marked OBJECT keys (folders cannot be marked) for the
	// batch-delete / multi-export flows.
	marked map[string]bool

	Gen     int
	Loading bool
	Err     string

	// session is a value copy of the cluster Session, assigned on OpenBrowser so
	// the screen renders against the live, scope-accented styles without holding
	// a back-pointer to the Component.
	session Session

	width, height int
}

// ActivePrefix is the concatenation of the drilled prefix segments ("" at root).
func (s *BrowserScreen) ActivePrefix() string {
	return strings.Join(s.prefixStack, "")
}

// Breadcrumb returns the bucket-rooted crumb segments for the header, derived
// from the prefix stack (consistent with peek crumbs: derive, never store).
// The first crumb is the bucket; each subsequent crumb is a drilled folder name
// (without its trailing slash).
func (s *BrowserScreen) Breadcrumb() []string {
	crumbs := make([]string, 0, len(s.prefixStack)+1)
	crumbs = append(crumbs, s.Bucket)
	for _, seg := range s.prefixStack {
		crumbs = append(crumbs, strings.TrimSuffix(seg, Delimiter))
	}
	return crumbs
}

// AtRoot reports whether the browser is at the bucket root (empty prefix stack).
func (s *BrowserScreen) AtRoot() bool { return len(s.prefixStack) == 0 }

// MarkedKeys returns the marked object keys in stable (sorted) order.
func (s *BrowserScreen) MarkedKeys() []string {
	keys := make([]string, 0, len(s.marked))
	for k, on := range s.marked {
		if on {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// MarkedCount reports how many object rows are marked.
func (s *BrowserScreen) MarkedCount() int { return len(s.MarkedKeys()) }

// Entries returns the loaded listing for the active prefix (folders first, then
// objects). Exported for integration assertions against the seeded fixtures.
func (s *BrowserScreen) Entries() []Entry { return s.entries }

// BrowserEntries is the Component-level accessor for the loaded listing.
func (c *Component) BrowserEntries() []Entry { return c.Browser.Entries() }

// reset clears the browser to a fresh life at the given prefix stack. Callers
// bump Gen first so in-flight results from the prior life are dropped.
func (s *BrowserScreen) reset() {
	s.entries = nil
	s.nextToken = ""
	s.filter = ""
	s.filtering = false
	s.marked = map[string]bool{}
	s.Err = ""
	s.Loading = true
	s.Tbl.SetCursor(0)
	s.rebuildRows()
}

// pushPrefix drills into a folder entry: append its segment, reset the listing.
func (s *BrowserScreen) pushPrefix(folderKey string) {
	seg := strings.TrimPrefix(folderKey, s.ActivePrefix())
	if seg == "" {
		return
	}
	s.prefixStack = append(s.prefixStack, seg)
}

// popPrefix pops one drilled segment. Reports false at root (the caller closes
// the surface instead).
func (s *BrowserScreen) popPrefix() bool {
	if len(s.prefixStack) == 0 {
		return false
	}
	s.prefixStack = s.prefixStack[:len(s.prefixStack)-1]
	return true
}

// applyPage merges a listing page into the browser, sorting folders above
// objects and re-deriving the relative-key display rows.
func (s *BrowserScreen) applyPage(page Page) {
	if page.Prefix != s.ActivePrefix() {
		return // stale prefix (drill changed under the load); gen guard also covers this
	}
	s.entries = append(s.entries, page.Entries...)
	s.nextToken = page.NextToken
	sortEntries(s.entries)
	s.Loading = false
	s.rebuildRows()
}

// sortEntries orders folders before objects, each group lexicographically by key.
func sortEntries(entries []Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsPrefix != entries[j].IsPrefix {
			return entries[i].IsPrefix // folders first
		}
		return entries[i].Key < entries[j].Key
	})
}

// visibleEntries are the entries matching the active filter, in display order.
func (s *BrowserScreen) visibleEntries() []Entry {
	if s.filter == "" {
		return s.entries
	}
	needle := strings.ToLower(s.filter)
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		if strings.Contains(strings.ToLower(s.relativeKey(e)), needle) {
			out = append(out, e)
		}
	}
	return out
}

// relativeKey is an entry's key relative to the active prefix (the displayed
// Key column value): a folder shows its trailing-slash segment, an object shows
// its name under the prefix.
func (s *BrowserScreen) relativeKey(e Entry) string {
	return strings.TrimPrefix(e.Key, s.ActivePrefix())
}

// SelectedEntry returns the entry under the cursor (from the visible/filtered
// set) and whether a row is selected.
func (s *BrowserScreen) SelectedEntry() (Entry, bool) {
	vis := s.visibleEntries()
	idx := s.Tbl.Cursor()
	if idx < 0 || idx >= len(vis) {
		return Entry{}, false
	}
	return vis[idx], true
}

// toggleMark flips the mark on the selected object row (folders are not
// markable).
func (s *BrowserScreen) toggleMark() {
	e, ok := s.SelectedEntry()
	if !ok || e.IsPrefix {
		return
	}
	if s.marked == nil {
		s.marked = map[string]bool{}
	}
	s.marked[e.Key] = !s.marked[e.Key]
	s.rebuildRows()
}

// clearMarks drops all marks.
func (s *BrowserScreen) clearMarks() {
	s.marked = map[string]bool{}
	s.rebuildRows()
}
