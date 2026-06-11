package browse

// Tests for the `/` filter grammar (filter_match.go): substring default,
// `re:` regex, `~` fuzzy subsequence, leading `!` inverse, and the
// invalid-regex inert behaviour — plus hegel properties for the inverse
// complement law and invalid-regex totality.

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/table"
	"hegel.dev/go/hegel"
)

// filterScreen builds a two-column list with the given rendered rows, the
// shape filteredRowIndexes consumes.
func filterScreen(rows []table.Row) *ListScreen {
	s := NewListScreen()
	s.width = 80
	s.Cols = []string{"State"}
	for _, row := range rows {
		s.IDs = append(s.IDs, row[0])
	}
	s.Rows = rows
	return &s
}

func filteredIDs(s *ListScreen, query string) []string {
	s.FilterQuery = query
	out := []string{}
	for _, i := range s.filteredRowIndexes(s.columnWindow(), s.Rows) {
		out = append(out, s.Rows[i][0])
	}
	return out
}

var filterSampleRows = []table.Row{
	{"bucket-alpha", "running"},
	{"bucket-beta", "stopped"},
	{"queue-gamma", "RUNNING"},
}

func TestFilterModes(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"substring default", "running", []string{"bucket-alpha", "queue-gamma"}},
		{"substring matches identifier", "beta", []string{"bucket-beta"}},
		{"inverse substring", "!running", []string{"bucket-beta"}},
		{"regex", "re:^bucket-", []string{"bucket-alpha", "bucket-beta"}},
		{"regex is case-insensitive", "re:running$", []string{"bucket-alpha", "queue-gamma"}},
		{"inverse regex", "!re:^bucket-", []string{"queue-gamma"}},
		{"fuzzy subsequence", "~balpha", []string{"bucket-alpha"}},
		{"fuzzy subsequence across words", "~qgam", []string{"queue-gamma"}},
		{"fuzzy non-match", "~zzz", []string{}},
		{"invalid regex is inert", "re:[", []string{"bucket-alpha", "bucket-beta", "queue-gamma"}},
		{"inverse with empty pattern hides all", "!", []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := filterScreen(filterSampleRows)
			if got := filteredIDs(s, tc.query); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("filteredIDs(%q) = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

func TestFilterErrorSurfacesRegexCompileFailure(t *testing.T) {
	s := filterScreen(filterSampleRows)
	s.FilterQuery = "re:["
	if got := s.FilterError(); got == "" {
		t.Fatal("FilterError = empty, want regex compile error text")
	}
	s.FilterQuery = "re:^bucket"
	if got := s.FilterError(); got != "" {
		t.Fatalf("FilterError = %q, want empty for valid regex", got)
	}
	s.FilterQuery = "plain"
	if got := s.FilterError(); got != "" {
		t.Fatalf("FilterError = %q, want empty for substring", got)
	}
}

// ---------------------------------------------------------------------------
// Property — inverse(X) = complement of match(X) over the same rows (PLAIN).
// For any base query X (not itself starting with '!'), prefixing '!' must
// select exactly the rows X does not, with order preserved.
// ---------------------------------------------------------------------------

var (
	propCellGen = hegel.SampledFrom([]string{"", "running", "stopped", "RUNNING", "bucket-a", "queue-b", "arn:aws:s3:::x"})
	propBaseGen = hegel.SampledFrom([]string{"run", "RUN", "bucket", "re:^bucket", "re:running$", "re:(a|b)", "~ba", "~qx", "zzz", "~", "re:"})
)

func TestProp_InverseFilterIsComplement(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 8))
		rows := make([]table.Row, 0, n)
		for i := 0; i < n; i++ {
			rows = append(rows, table.Row{
				hegel.Draw(ht, propCellGen),
				hegel.Draw(ht, propCellGen),
			})
		}
		base := hegel.Draw(ht, propBaseGen)

		s := filterScreen(rows)
		window := s.columnWindow()
		s.FilterQuery = base
		matched := s.filteredRowIndexes(window, s.Rows)
		s.FilterQuery = "!" + base
		inverted := s.filteredRowIndexes(window, s.Rows)

		inMatched := map[int]bool{}
		for _, i := range matched {
			inMatched[i] = true
		}
		complement := []int{}
		for i := range rows {
			if !inMatched[i] {
				complement = append(complement, i)
			}
		}
		if !reflect.DeepEqual(inverted, complement) {
			ht.Fatalf("query %q: inverted=%v, want complement %v of matched=%v over %d rows",
				base, inverted, complement, matched, n)
		}
	})
}

// ---------------------------------------------------------------------------
// Property — an invalid regex never hides a row (PLAIN): the filter is inert
// until the pattern compiles, with or without the '!' prefix.
// ---------------------------------------------------------------------------

func TestProp_InvalidRegexShowsAllRows(t *testing.T) {
	invalidGen := hegel.SampledFrom([]string{"re:[", "re:(", "re:a{2,1}", "re:*", "!re:["})
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 8))
		rows := make([]table.Row, 0, n)
		for i := 0; i < n; i++ {
			rows = append(rows, table.Row{hegel.Draw(ht, propCellGen), hegel.Draw(ht, propCellGen)})
		}
		query := hegel.Draw(ht, invalidGen)

		s := filterScreen(rows)
		s.FilterQuery = query
		got := s.filteredRowIndexes(s.columnWindow(), s.Rows)
		if len(got) != len(rows) {
			ht.Fatalf("query %q hid rows: %d shown of %d", query, len(got), len(rows))
		}
		if s.FilterError() == "" {
			ht.Fatalf("query %q: FilterError empty, want compile error", query)
		}
	})
}
