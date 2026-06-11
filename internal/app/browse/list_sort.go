package browse

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
)

// Local table sorting: a stable, presentation-layer permutation applied
// between filtering and display (displayedRowIndexes). The arrival-ordered
// IDs/Rows/ListProps arrays and the IDIndex/RefIndex maps are never
// reordered, so detail patching, marks, and clearing the sort stay trivial.
// The sort re-applies on every setTable — each page arrival and detail
// patch — and persists as the view definition's sortColumn through
// Host.SaveSort.

// FormatSort renders the persisted view-definition form ("Column:asc" /
// "Column:desc"), the k9s sortColumn syntax over a1s column names. An empty
// column means arrival order and renders as "".
func FormatSort(column string, desc bool) string {
	if column == "" {
		return ""
	}
	if desc {
		return column + ":desc"
	}
	return column + ":asc"
}

// ParseSort parses the persisted sortColumn form. The direction is the LAST
// colon-separated segment, so tag columns compose ("tag:Team:desc").
func ParseSort(saved string) (column string, desc bool, ok bool) {
	idx := strings.LastIndex(saved, ":")
	if idx <= 0 {
		return "", false, false
	}
	switch saved[idx+1:] {
	case "asc":
		return saved[:idx], false, true
	case "desc":
		return saved[:idx], true, true
	default:
		return "", false, false
	}
}

// SetSavedSort seeds the local sort from a view definition's persisted
// sortColumn. Unparseable values and columns outside the current selection
// (Identifier + Cols) are ignored — arrival order — rather than errors,
// the same fall-back posture as theme and fetch settings.
func (s *ListScreen) SetSavedSort(saved string) {
	s.SortColumn, s.SortDesc = "", false
	column, desc, ok := ParseSort(saved)
	if !ok {
		return
	}
	if column != ImplicitIdentifierColumn && !slices.Contains(s.Cols, column) {
		return
	}
	s.SortColumn, s.SortDesc = column, desc
}

// SortDigitKey resolves a plain digit press to a 1-based sort-column
// position (`1`–`9`, `0` = 10th); false for everything else.
func SortDigitKey(msg tea.KeyPressMsg) (int, bool) {
	key := msg.Key()
	if key.Mod != 0 || key.Code < '0' || key.Code > '9' {
		return 0, false
	}
	if key.Code == '0' {
		return 10, true
	}
	return int(key.Code - '0'), true
}

// CycleSort applies a digit press: position pos counts the VISIBLE columns
// of the current window (mark column excluded, Identifier is 1). The
// addressed column cycles asc → desc → clear-to-arrival-order; a different
// column starts at asc. The table re-projects and the new state persists
// into the active type's view definition.
func (s *ListScreen) CycleSort(h Host, pos int) {
	name := ""
	count := 0
	for _, n := range s.columnWindow().names {
		if n == "" { // the mark column has no sortable identity
			continue
		}
		count++
		if count == pos {
			name = n
			break
		}
	}
	if name == "" {
		return
	}
	switch {
	case s.SortColumn != name:
		s.SortColumn, s.SortDesc = name, false
	case !s.SortDesc:
		s.SortDesc = true
	default:
		s.SortColumn, s.SortDesc = "", false
	}
	s.setTable(h, s.VisibleColumns(), s.Rows)
	h.SaveSort(FormatSort(s.SortColumn, s.SortDesc))
}

// sortIndicatorTitle renders a header title, appending the k9s-style ↑/↓
// indicator to the locally-sorted column.
func (s *ListScreen) sortIndicatorTitle(name string) string {
	if name != s.SortColumn {
		return name
	}
	if s.SortDesc {
		return name + " ↓"
	}
	return name + " ↑"
}

// displayedRowIndexes is the projection order: filter, then the stable
// local sort.
func (s *ListScreen) displayedRowIndexes(window columnWindowSpec, rows []table.Row) []int {
	return s.sortedRowIndexes(s.filteredRowIndexes(window, rows), rows)
}

// sortCellIndex is the row-cell index of the sorted column, or -1 when the
// sort is cleared or the column left the current selection (ignored, not an
// error). The cell layout matches buildRow: [mark?] identifier data...
func (s *ListScreen) sortCellIndex() int {
	if s.SortColumn == "" {
		return -1
	}
	offset := 0
	if s.showMarkColumn() {
		offset = 1
	}
	if s.SortColumn == ImplicitIdentifierColumn {
		return offset
	}
	idx := slices.Index(s.Cols, s.SortColumn)
	if idx < 0 {
		return -1
	}
	return offset + 1 + idx
}

// sortedRowIndexes stably reorders the filtered arrival-order indexes by
// the sorted column's cell value. Ties — and the cleared state — keep
// arrival order; empty cells sort last in both directions so sparse
// not-yet-fetched detail stays out of the way.
func (s *ListScreen) sortedRowIndexes(indexes []int, rows []table.Row) []int {
	cellIdx := s.sortCellIndex()
	if cellIdx < 0 {
		return indexes
	}
	cell := func(rowIdx int) string {
		if rowIdx < 0 || rowIdx >= len(rows) || cellIdx >= len(rows[rowIdx]) {
			return ""
		}
		return rows[rowIdx][cellIdx]
	}
	out := slices.Clone(indexes)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := cell(out[i]), cell(out[j])
		if (a == "") != (b == "") {
			return b == "" // empty cells last regardless of direction
		}
		c := compareCells(a, b)
		if c == 0 {
			return false // stable: ties keep arrival order
		}
		if s.SortDesc {
			return c > 0
		}
		return c < 0
	})
	return out
}

// compareCells orders two cell values: numerically when both parse as
// numbers, else case-insensitively.
func compareCells(a, b string) int {
	fa, errA := strconv.ParseFloat(strings.TrimSpace(a), 64)
	fb, errB := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if errA == nil && errB == nil {
		switch {
		case fa < fb:
			return -1
		case fa > fb:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}
