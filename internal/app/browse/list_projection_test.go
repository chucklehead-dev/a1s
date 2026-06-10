package browse

import (
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/table"
)

// TestIdentifierColumnWidth pins the live identifier-width arithmetic that
// columnWindow feeds from: the content-aware width (+2 padding), the
// len("Identifier") header floor, the historical 40% soft cap (floored at 20),
// and the property-starvation guard (8 cells per property column).
func TestIdentifierColumnWidth(t *testing.T) {
	longID := "a-very-long-resource-identifier-that-exceeds-the-soft-cap"
	tests := []struct {
		name  string
		width int
		props int
		ids   []string
		want  int
	}{
		{"no ids takes header width plus padding", 100, 1, nil, 12},
		{"short ids keep header floor", 100, 2, []string{"id-1", "id-2"}, 12},
		{"content-aware width tracks longest id", 100, 1, []string{"short", "a-longer-identifier"}, 21},
		{"long ids cap at 40 percent", 100, 1, []string{longID}, 40},
		{"soft cap floors at 20 on narrow tables", 40, 1, []string{longID}, 20},
		{"starvation guard yields to property floors", 50, 5, []string{longID}, 50 - 5*8},
		{"starved tables fall back to header width", 20, 2, []string{longID}, len("Identifier")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IdentifierColumnWidth(tc.width, tc.props, tc.ids); got != tc.want {
				t.Fatalf("IdentifierColumnWidth(%d, %d, %v) = %d, want %d", tc.width, tc.props, tc.ids, got, tc.want)
			}
		})
	}
}

func TestResourceColumnWindowPansFullColumns(t *testing.T) {
	s := NewListScreen()
	s.width = 100
	s.IDs = []string{"id"}
	s.Cols = []string{"A", "B", "C", "D", "E"}
	s.Rows = []table.Row{{"id", "a", "b", "c", "d", "e"}}

	initial := s.VisibleColumns()
	if got, want := columnTitles(initial), []string{"Identifier", "A", "B", "C", "D", "E"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("initial columns = %v, want %v", got, want)
	}
	initialAWidth := initial[1].Width

	s.ColumnOffset = 1
	panned := s.VisibleColumns()
	if got, want := columnTitles(panned), []string{"Identifier", "B", "C", "D", "E"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("panned columns = %v, want %v", got, want)
	}
	if panned[1].Width <= initialAWidth {
		t.Fatalf("panned column width = %d, want wider than initial %d", panned[1].Width, initialAWidth)
	}
	if got, want := s.visibleRows(s.Rows), []table.Row{{"id", "b", "c", "d", "e"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("panned rows = %#v, want %#v", got, want)
	}
}

func TestResourceColumnWindowPinsMarkAndIdentifier(t *testing.T) {
	s := NewListScreen()
	s.width = 28
	s.IDs = []string{"id"}
	s.Cols = []string{"A", "B", "C", "D", "E"}
	s.Rows = []table.Row{{"*", "id", "a", "b", "c", "d", "e"}}
	s.Tbl.SetMarks(map[Ref]struct{}{{Identifier: "id"}: {}})
	s.ColumnOffset = 2

	if got, want := columnTitles(s.VisibleColumns()), []string{"M", "Identifier", "C", "D"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("marked columns = %v, want %v", got, want)
	}
	if got, want := s.visibleRows(s.Rows), []table.Row{{"*", "id", "c", "d"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("marked rows = %#v, want %#v", got, want)
	}
}

func columnTitles(cols []table.Column) []string {
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = col.Title
	}
	return out
}

// TestBuildResourceRowWithOriginDetailOverridesListProperties pins the
// detail-wins-over-list-properties rule on the live row builder.
func TestBuildResourceRowWithOriginDetailOverridesListProperties(t *testing.T) {
	lookup := func(id string) (string, bool) {
		if id == "bucket-a" {
			return `{"Arn":"detail-a","State":"fresh"}`, true
		}
		return "", false
	}

	hit := buildRowWithOrigin("bucket-a", `{"Arn":"list-a","State":"old"}`, []string{"Arn", "State"}, lookup, Origin{})
	if want := (table.Row{"bucket-a", "detail-a", "fresh"}); !reflect.DeepEqual(hit, want) {
		t.Fatalf("detail-hit row = %#v, want %#v", hit, want)
	}

	miss := buildRowWithOrigin("bucket-b", `{"Arn":"list-b","State":"list-only"}`, []string{"Arn", "State"}, lookup, Origin{})
	if want := (table.Row{"bucket-b", "list-b", "list-only"}); !reflect.DeepEqual(miss, want) {
		t.Fatalf("detail-miss row = %#v, want %#v", miss, want)
	}
}

// TestBuildResourceRowWithOriginMissingPropertiesKeepRowShape pins that absent
// list properties still yield one cell per selected column.
func TestBuildResourceRowWithOriginMissingPropertiesKeepRowShape(t *testing.T) {
	row := buildRowWithOrigin("bucket-a", "", []string{"Arn", "State"}, nil, Origin{})
	if want := (table.Row{"bucket-a", "", ""}); !reflect.DeepEqual(row, want) {
		t.Fatalf("row = %#v, want %#v", row, want)
	}
}

func TestBuildResourceRowWithOriginMetadataColumns(t *testing.T) {
	row := buildRowWithOrigin(
		"bucket-a",
		`{"Arn":"arn:a"}`,
		[]string{ColumnAccountID, ColumnRegion, "Arn"},
		nil,
		Origin{AccountID: "222222222222", Region: "us-west-2"},
	)

	want := table.Row{"bucket-a", "222222222222", "us-west-2", "arn:a"}
	if !reflect.DeepEqual(row, want) {
		t.Fatalf("row = %#v, want %#v", row, want)
	}
}

// TestIdentifierColumnWidthInvariants sweeps a grid of widths/column counts and
// asserts the live identifier-width floors hold: never below the Identifier
// header, and never starving property columns of their 8-cell floor when the
// table can satisfy both.
func TestIdentifierColumnWidthInvariants(t *testing.T) {
	longID := strings.Repeat("x", 64)
	for _, w := range []int{1, 8, 20, 40, 80, 100, 200, 500} {
		for n := 1; n <= 6; n++ {
			idW := IdentifierColumnWidth(w, n, []string{longID})
			if idW < len("Identifier") {
				t.Errorf("w=%d n=%d: idW=%d violates the Identifier header floor", w, n, idW)
			}
			if w-n*8 >= len("Identifier") && idW > w-n*8 {
				t.Errorf("w=%d n=%d: idW=%d starves property columns of their 8-cell floor", w, n, idW)
			}
		}
	}
}
