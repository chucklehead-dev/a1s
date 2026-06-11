package browse

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// sortFakeHost is the minimal browse.Host for driving CycleSort in package
// tests: it records SaveSort calls and serves an empty live snapshot.
type sortFakeHost struct {
	session Session
	saved   []string
}

func newSortFakeHost() *sortFakeHost {
	return &sortFakeHost{session: Session{
		SchemaCols: map[string][]string{},
		ListCache:  map[string]*ListCacheEntry{},
	}}
}

func (f *sortFakeHost) Snapshot() Snapshot                         { return Snapshot{} }
func (f *sortFakeHost) Session() *Session                          { return &f.session }
func (f *sortFakeHost) Lister() awsclient.ResourceLister           { return nil }
func (f *sortFakeHost) SchemaDescriber() awsclient.SchemaDescriber { return nil }
func (f *sortFakeHost) DetailRequest(ref Ref, priority bool) (fetch.DetailRequest, error) {
	return fetch.DetailRequest{}, nil
}
func (f *sortFakeHost) Origin(scope Scope) Origin                                          { return Origin{} }
func (f *sortFakeHost) GroupListingErrors() int                                            { return 0 }
func (f *sortFakeHost) SetStatus(status string)                                            {}
func (f *sortFakeHost) SetBusy(busy bool) tea.Cmd                                          { return nil }
func (f *sortFakeHost) Navigate(surface Surface)                                           {}
func (f *sortFakeHost) GoBack() tea.Cmd                                                    { return nil }
func (f *sortFakeHost) ApplyColumns(cols []string) tea.Cmd                                 { return nil }
func (f *sortFakeHost) SaveSort(sort string)                                               { f.saved = append(f.saved, sort) }
func (f *sortFakeHost) Reload() tea.Cmd                                                    { return nil }
func (f *sortFakeHost) ReportAWSError(operation string, scope Scope, id string, err error) {}

func TestFormatParseSort_RoundTripAndForms(t *testing.T) {
	tests := []struct {
		saved  string
		column string
		desc   bool
		ok     bool
	}{
		{"Arn:asc", "Arn", false, true},
		{"Arn:desc", "Arn", true, true},
		{"Identifier:asc", "Identifier", false, true},
		// Tag columns compose: the direction is the LAST segment.
		{"tag:Team:desc", "tag:Team", true, true},
		{"tag:Team:asc", "tag:Team", false, true},
		{"", "", false, false},
		{"Arn", "", false, false},
		{"Arn:up", "", false, false},
		{":asc", "", false, false},
	}
	for _, tc := range tests {
		column, desc, ok := ParseSort(tc.saved)
		if column != tc.column || desc != tc.desc || ok != tc.ok {
			t.Errorf("ParseSort(%q) = (%q, %v, %v), want (%q, %v, %v)",
				tc.saved, column, desc, ok, tc.column, tc.desc, tc.ok)
		}
		if !tc.ok {
			continue
		}
		if got := FormatSort(tc.column, tc.desc); got != tc.saved {
			t.Errorf("FormatSort(%q, %v) = %q, want %q", tc.column, tc.desc, got, tc.saved)
		}
	}
	if got := FormatSort("", true); got != "" {
		t.Errorf("FormatSort(\"\", true) = %q, want \"\"", got)
	}
}

func TestSetSavedSort_ValidatesAgainstSelection(t *testing.T) {
	s := NewListScreen()
	s.Cols = []string{"Arn", "tag:Team"}

	s.SetSavedSort("Arn:desc")
	if s.SortColumn != "Arn" || !s.SortDesc {
		t.Fatalf("saved sort not restored: %q desc=%v", s.SortColumn, s.SortDesc)
	}
	s.SetSavedSort("Identifier:asc")
	if s.SortColumn != "Identifier" || s.SortDesc {
		t.Fatalf("Identifier sort not restored: %q desc=%v", s.SortColumn, s.SortDesc)
	}
	s.SetSavedSort("tag:Team:asc")
	if s.SortColumn != "tag:Team" {
		t.Fatalf("tag sort not restored: %q", s.SortColumn)
	}
	// A column outside the selection is ignored (arrival order), not an error.
	s.SetSavedSort("State:asc")
	if s.SortColumn != "" {
		t.Fatalf("unselected column should clear the sort, got %q", s.SortColumn)
	}
	s.SetSavedSort("garbage")
	if s.SortColumn != "" || s.SortDesc {
		t.Fatalf("unparseable sort should clear, got %q desc=%v", s.SortColumn, s.SortDesc)
	}
}

// sortableScreen builds a list screen with one data column and the given
// cell values, arrival order preserved in IDs/Rows.
func sortableScreen(vals []string) ListScreen {
	s := NewListScreen()
	s.width = 80
	s.Cols = []string{"Val"}
	for i, v := range vals {
		id := fmt.Sprintf("id-%02d", i)
		s.IDs = append(s.IDs, id)
		s.Rows = append(s.Rows, table.Row{id, v})
	}
	return s
}

func TestCycleSort_ThreeStateCycleAndPersistence(t *testing.T) {
	h := newSortFakeHost()
	s := sortableScreen([]string{"b", "a", "c"})

	// Digit 2 = first data column (Identifier is 1): asc, then desc, then clear.
	s.CycleSort(h, 2)
	if s.SortColumn != "Val" || s.SortDesc {
		t.Fatalf("first press = (%q, desc=%v), want (Val, asc)", s.SortColumn, s.SortDesc)
	}
	if got := s.visibleRows(s.Rows); !reflect.DeepEqual(got, []table.Row{{"id-01", "a"}, {"id-00", "b"}, {"id-02", "c"}}) {
		t.Fatalf("asc rows = %v", got)
	}
	s.CycleSort(h, 2)
	if s.SortColumn != "Val" || !s.SortDesc {
		t.Fatalf("second press = (%q, desc=%v), want (Val, desc)", s.SortColumn, s.SortDesc)
	}
	if got := s.visibleRows(s.Rows); !reflect.DeepEqual(got, []table.Row{{"id-02", "c"}, {"id-00", "b"}, {"id-01", "a"}}) {
		t.Fatalf("desc rows = %v", got)
	}
	s.CycleSort(h, 2)
	if s.SortColumn != "" {
		t.Fatalf("third press should clear to arrival order, got %q", s.SortColumn)
	}
	if got := s.visibleRows(s.Rows); !reflect.DeepEqual(got, []table.Row{{"id-00", "b"}, {"id-01", "a"}, {"id-02", "c"}}) {
		t.Fatalf("cleared rows = %v (arrival order lost)", got)
	}
	// Each press persisted the new state through the Host.
	if want := []string{"Val:asc", "Val:desc", ""}; !reflect.DeepEqual(h.saved, want) {
		t.Fatalf("SaveSort calls = %v, want %v", h.saved, want)
	}

	// Digit 1 sorts the Identifier column; a different digit restarts at asc.
	s.CycleSort(h, 1)
	if s.SortColumn != ImplicitIdentifierColumn || s.SortDesc {
		t.Fatalf("digit 1 = (%q, desc=%v), want (Identifier, asc)", s.SortColumn, s.SortDesc)
	}
	// An out-of-range digit is a no-op.
	before := s.SortColumn
	s.CycleSort(h, 9)
	if s.SortColumn != before {
		t.Fatalf("out-of-range digit changed sort to %q", s.SortColumn)
	}
}

func TestSortIndicator_HeaderShowsDirection(t *testing.T) {
	h := newSortFakeHost()
	s := sortableScreen([]string{"b", "a"})

	s.CycleSort(h, 2)
	if got := columnTitles(s.VisibleColumns()); !reflect.DeepEqual(got, []string{"Identifier", "Val ↑"}) {
		t.Fatalf("asc titles = %v, want [Identifier Val ↑]", got)
	}
	s.CycleSort(h, 2)
	if got := columnTitles(s.VisibleColumns()); !reflect.DeepEqual(got, []string{"Identifier", "Val ↓"}) {
		t.Fatalf("desc titles = %v, want [Identifier Val ↓]", got)
	}
	s.CycleSort(h, 2)
	if got := columnTitles(s.VisibleColumns()); !reflect.DeepEqual(got, []string{"Identifier", "Val"}) {
		t.Fatalf("cleared titles = %v, want [Identifier Val]", got)
	}
}

func TestSortEmptyCellsLast_BothDirections(t *testing.T) {
	s := sortableScreen([]string{"", "b", "", "a"})
	s.SortColumn, s.SortDesc = "Val", false
	if got := s.visibleRows(s.Rows); !reflect.DeepEqual(got, []table.Row{{"id-03", "a"}, {"id-01", "b"}, {"id-00", ""}, {"id-02", ""}}) {
		t.Fatalf("asc rows = %v (empties should be last, arrival-stable)", got)
	}
	s.SortDesc = true
	if got := s.visibleRows(s.Rows); !reflect.DeepEqual(got, []table.Row{{"id-01", "b"}, {"id-03", "a"}, {"id-00", ""}, {"id-02", ""}}) {
		t.Fatalf("desc rows = %v (empties should be last, arrival-stable)", got)
	}
}

func TestSortNumericCells_CompareAsNumbers(t *testing.T) {
	s := sortableScreen([]string{"10", "9", "100"})
	s.SortColumn = "Val"
	if got := s.visibleRows(s.Rows); !reflect.DeepEqual(got, []table.Row{{"id-01", "9"}, {"id-00", "10"}, {"id-02", "100"}}) {
		t.Fatalf("numeric asc rows = %v, want 9 < 10 < 100", got)
	}
}

// sortCellValues is the small overlapping value domain for the sort
// properties: duplicates force tie-breaking, numbers exercise the numeric
// comparator, empties exercise the empty-last rule, case variants the
// case-insensitive compare.
var sortCellValues = hegel.SampledFrom([]string{"", "a", "A", "b", "zz", "1", "9", "10", "2.5"})

// TestSortedRowIndexes_PermutationProperty: whatever the data, direction, and
// column, sorting is a PERMUTATION of the displayed indexes — no row is ever
// lost or invented by the projection.
func TestSortedRowIndexes_PermutationProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		vals := hegel.Draw(ht, hegel.Lists(sortCellValues).MinSize(0).MaxSize(12))
		s := sortableScreen(vals)
		s.SortColumn = hegel.Draw(ht, hegel.SampledFrom([]string{"Val", ImplicitIdentifierColumn}))
		s.SortDesc = hegel.Draw(ht, hegel.SampledFrom([]bool{false, true}))

		window := s.columnWindow()
		in := s.filteredRowIndexes(window, s.Rows)
		got := s.sortedRowIndexes(in, s.Rows)

		if len(got) != len(in) {
			ht.Fatalf("sorted %d indexes from %d", len(got), len(in))
		}
		a, b := slices.Clone(in), slices.Clone(got)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			ht.Fatalf("not a permutation: in=%v out=%v", in, got)
		}
	})
}

// TestSortedRowIndexes_StableAcrossPageArrival: the sort is stable (ties keep
// arrival order) and metamorphically consistent with pagination — sorting the
// rows that arrived so far equals the full sort restricted to those rows, so
// re-applying the sort as each page lands never reshuffles equal keys.
func TestSortedRowIndexes_StableAcrossPageArrival(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		vals := hegel.Draw(ht, hegel.Lists(sortCellValues).MinSize(1).MaxSize(12))
		s := sortableScreen(vals)
		s.SortColumn = "Val"
		s.SortDesc = hegel.Draw(ht, hegel.SampledFrom([]bool{false, true}))

		all := make([]int, len(vals))
		for i := range all {
			all[i] = i
		}
		sortedAll := s.sortedRowIndexes(all, s.Rows)

		// Stability: equal cells appear in arrival order.
		for i := 1; i < len(sortedAll); i++ {
			a, b := vals[sortedAll[i-1]], vals[sortedAll[i]]
			equal := (a == "" && b == "") || (a != "" && b != "" && compareCells(a, b) == 0)
			if equal && sortedAll[i-1] > sortedAll[i] {
				ht.Fatalf("equal cells out of arrival order: %v (vals %v)", sortedAll, vals)
			}
		}

		// Page arrival: sort(prefix) == sort(all) restricted to the prefix.
		cut := hegel.Draw(ht, hegel.Integers(1, len(vals)))
		sortedPrefix := s.sortedRowIndexes(all[:cut], s.Rows)
		var restricted []int
		for _, idx := range sortedAll {
			if idx < cut {
				restricted = append(restricted, idx)
			}
		}
		if !slices.Equal(sortedPrefix, restricted) {
			ht.Fatalf("page-arrival mismatch: prefix sort %v, full sort restricted %v (vals %v, cut %d)",
				sortedPrefix, restricted, vals, cut)
		}
	})
}
