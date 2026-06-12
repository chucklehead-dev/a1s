package filterspec

// Tests for the `/` filter grammar: substring default, `re:` regex, `~` fuzzy
// subsequence, leading `!` inverse, and the invalid-regex inert behaviour —
// plus hegel properties for the inverse complement law and invalid-regex
// totality. Ported from the original browse filter_match tests, now over the
// pure cell-list Match API rather than a ListScreen.

import (
	"reflect"
	"testing"

	"hegel.dev/go/hegel"
)

// row is one candidate row's matchable cells.
type row []string

func filteredIDs(rows []row, ids []string, query string) []string {
	spec := Parse(query)
	out := []string{}
	for i, r := range rows {
		if spec.Inert() {
			out = append(out, ids[i])
			continue
		}
		if spec.Match(r) {
			out = append(out, ids[i])
		}
	}
	return out
}

var (
	filterSampleIDs  = []string{"bucket-alpha", "bucket-beta", "queue-gamma"}
	filterSampleRows = []row{
		{"bucket-alpha", "running"},
		{"bucket-beta", "stopped"},
		{"queue-gamma", "RUNNING"},
	}
)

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
		{"empty query shows all", "", []string{"bucket-alpha", "bucket-beta", "queue-gamma"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := filteredIDs(filterSampleRows, filterSampleIDs, tc.query); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("filteredIDs(%q) = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

func TestErrSurfacesRegexCompileFailure(t *testing.T) {
	if spec := Parse("re:["); spec.Err() == nil || !spec.Inert() {
		t.Fatalf("Parse(re:[) Err=%v Inert=%v, want non-nil err and inert", spec.Err(), spec.Inert())
	}
	if spec := Parse("re:^bucket"); spec.Err() != nil || spec.Inert() {
		t.Fatalf("Parse(re:^bucket) Err=%v Inert=%v, want clean", spec.Err(), spec.Inert())
	}
	if spec := Parse("plain"); spec.Err() != nil || spec.Inert() {
		t.Fatalf("Parse(plain) Err=%v Inert=%v, want clean", spec.Err(), spec.Inert())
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

func matchedIndexes(rows []row, query string) []int {
	spec := Parse(query)
	out := []int{}
	for i, r := range rows {
		if spec.Inert() {
			out = append(out, i)
			continue
		}
		if spec.Match(r) {
			out = append(out, i)
		}
	}
	return out
}

func TestProp_InverseFilterIsComplement(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 8))
		rows := make([]row, 0, n)
		for i := 0; i < n; i++ {
			rows = append(rows, row{hegel.Draw(ht, propCellGen), hegel.Draw(ht, propCellGen)})
		}
		base := hegel.Draw(ht, propBaseGen)

		matched := matchedIndexes(rows, base)
		inverted := matchedIndexes(rows, "!"+base)

		// An invalid-regex base is inert in BOTH forms (the `!` does not flip an
		// inert spec): inverted equals matched, not the complement.
		if Parse(base).Inert() {
			if !reflect.DeepEqual(inverted, matched) {
				ht.Fatalf("query %q inert: inverted=%v, want matched=%v", base, inverted, matched)
			}
			return
		}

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
		rows := make([]row, 0, n)
		for i := 0; i < n; i++ {
			rows = append(rows, row{hegel.Draw(ht, propCellGen), hegel.Draw(ht, propCellGen)})
		}
		query := hegel.Draw(ht, invalidGen)

		got := matchedIndexes(rows, query)
		if len(got) != len(rows) {
			ht.Fatalf("query %q hid rows: %d shown of %d", query, len(got), len(rows))
		}
		if Parse(query).Err() == nil {
			ht.Fatalf("query %q: Err nil, want compile error", query)
		}
	})
}
