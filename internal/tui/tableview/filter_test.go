package tableview

import (
	"reflect"
	"testing"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/tui/filterspec"
)

var filterRows = []table.Row{
	{"bucket-alpha", "running"},
	{"bucket-beta", "stopped"},
	{"queue-gamma", "RUNNING"},
}

var filterKeys = []string{"a", "b", "c"}

func TestFilterKeepsMatchingRowsAndKeys(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		wantRows [][]string
		wantKeys []string
	}{
		{"substring", "running", [][]string{{"bucket-alpha", "running"}, {"queue-gamma", "RUNNING"}}, []string{"a", "c"}},
		{"inverse", "!running", [][]string{{"bucket-beta", "stopped"}}, []string{"b"}},
		{"regex", "re:^bucket-", [][]string{{"bucket-alpha", "running"}, {"bucket-beta", "stopped"}}, []string{"a", "b"}},
		{"fuzzy", "~qgam", [][]string{{"queue-gamma", "RUNNING"}}, []string{"c"}},
		{"no match", "~zzz", [][]string{}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, keys := Filter(filterRows, filterKeys, filterspec.Parse(tc.query), nil)
			gotRows := make([][]string, 0, len(rows))
			for _, r := range rows {
				gotRows = append(gotRows, []string(r))
			}
			if len(gotRows) == 0 {
				gotRows = [][]string{}
			}
			if !reflect.DeepEqual(gotRows, tc.wantRows) {
				t.Fatalf("rows = %v, want %v", gotRows, tc.wantRows)
			}
			if !reflect.DeepEqual(keys, tc.wantKeys) {
				t.Fatalf("keys = %v, want %v", keys, tc.wantKeys)
			}
		})
	}
}

func TestFilterInertSpecPassesEveryRow(t *testing.T) {
	// Empty query and a not-yet-valid regex both leave every row visible and
	// return the SAME slices (no allocation), so a filter never hides rows
	// while the pattern is still being typed.
	for _, q := range []string{"", "re:["} {
		rows, keys := Filter(filterRows, filterKeys, filterspec.Parse(q), nil)
		if len(rows) != len(filterRows) || len(keys) != len(filterKeys) {
			t.Fatalf("query %q: kept %d rows / %d keys, want all", q, len(rows), len(keys))
		}
	}
}

func TestFilterCellSelectorExcludesColumns(t *testing.T) {
	// A cells selector restricts the match to chosen columns: matching only the
	// state column means an identifier substring no longer selects the row.
	stateOnly := func(r table.Row) []string {
		if len(r) < 2 {
			return nil
		}
		return r[1:]
	}
	rows, keys := Filter(filterRows, filterKeys, filterspec.Parse("bucket"), stateOnly)
	if len(rows) != 0 || len(keys) != 0 {
		t.Fatalf("state-only filter on identifier text matched %d rows, want 0", len(rows))
	}
	rows, _ = Filter(filterRows, filterKeys, filterspec.Parse("stopped"), stateOnly)
	if len(rows) != 1 || rows[0][0] != "bucket-beta" {
		t.Fatalf("state-only filter = %v, want the stopped row", rows)
	}
}

func TestFilterRowsKeyless(t *testing.T) {
	rows := FilterRows(filterRows, filterspec.Parse("queue"), nil)
	if len(rows) != 1 || rows[0][0] != "queue-gamma" {
		t.Fatalf("FilterRows = %v, want the queue row", rows)
	}
}
