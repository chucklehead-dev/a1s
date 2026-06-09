package main

import (
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
)

// TestBuildResourceColumns_ExactWidths pins the responsive width arithmetic for
// representative cases — the math the golden frames only exercise indirectly.
func TestBuildResourceColumns_ExactWidths(t *testing.T) {
	tests := []struct {
		name    string
		width   int
		cols    []string
		want    []int // expected widths, Identifier first
		wantTtl []string
	}{
		{"no cols takes full width", 100, nil, []int{100}, []string{"Identifier"}},
		{"no cols, non-positive width defaults to 80", 0, nil, []int{80}, []string{"Identifier"}},
		{"no cols, negative width defaults to 80", -5, nil, []int{80}, []string{"Identifier"}},
		{"one col, identifier fits header", 100, []string{"Arn"}, []int{12, 88}, []string{"Identifier", "Arn"}},
		{"two cols, identifier fits header", 100, []string{"Arn", "State"}, []int{12, 44, 44}, []string{"Identifier", "Arn", "State"}},
		{"identifier fits header at narrow width", 40, []string{"Arn"}, []int{12, 28}, []string{"Identifier", "Arn"}},
		{"per-col floor of 8 binds with many cols", 50, []string{"a", "b", "c", "d", "e"}, []int{10, 8, 8, 8, 8, 8}, []string{"Identifier", "a", "b", "c", "d", "e"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildResourceColumns(tc.width, tc.cols)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d columns, want %d", len(got), len(tc.want))
			}
			for i := range got {
				if got[i].Width != tc.want[i] {
					t.Errorf("col %d width = %d, want %d", i, got[i].Width, tc.want[i])
				}
				if got[i].Title != tc.wantTtl[i] {
					t.Errorf("col %d title = %q, want %q", i, got[i].Title, tc.wantTtl[i])
				}
			}
		})
	}
}

func TestResourceColumnWindowPansFullColumns(t *testing.T) {
	s := newResourceListScreen()
	s.width = 100
	s.ids = []string{"id"}
	s.cols = []string{"A", "B", "C", "D", "E"}
	s.rows = []table.Row{{"id", "a", "b", "c", "d", "e"}}

	initial := s.columns()
	if got, want := columnTitles(initial), []string{"Identifier", "A", "B", "C", "D", "E"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("initial columns = %v, want %v", got, want)
	}
	initialAWidth := initial[1].Width

	s.columnOffset = 1
	panned := s.columns()
	if got, want := columnTitles(panned), []string{"Identifier", "B", "C", "D", "E"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("panned columns = %v, want %v", got, want)
	}
	if panned[1].Width <= initialAWidth {
		t.Fatalf("panned column width = %d, want wider than initial %d", panned[1].Width, initialAWidth)
	}
	if got, want := s.visibleRows(s.rows), []table.Row{{"id", "b", "c", "d", "e"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("panned rows = %#v, want %#v", got, want)
	}
}

func TestResourceColumnWindowPinsMarkAndIdentifier(t *testing.T) {
	s := newResourceListScreen()
	s.width = 28
	s.ids = []string{"id"}
	s.cols = []string{"A", "B", "C", "D", "E"}
	s.rows = []table.Row{{"*", "id", "a", "b", "c", "d", "e"}}
	s.tbl.SetMarks(map[resourceRef]struct{}{{identifier: "id"}: {}})
	s.columnOffset = 2

	if got, want := columnTitles(s.columns()), []string{"M", "Identifier", "C", "D"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("marked columns = %v, want %v", got, want)
	}
	if got, want := s.visibleRows(s.rows), []table.Row{{"*", "id", "c", "d"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("marked rows = %#v, want %#v", got, want)
	}
}

func TestResourceFilterMatchesVisibleColumnsOnly(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.resourceList.cols = []string{"Arn", "State"}
	m.resourceList.ids = []string{"alpha", "beta"}
	m.resourceList.scopes = []browseScope{m.browseScope(), m.browseScope()}
	m.resourceList.listProps = []string{
		`{"Arn":"arn:aws:test::alpha","State":"stopped"}`,
		`{"Arn":"arn:aws:test::beta","State":"running"}`,
	}
	m.resourceList.rows = m.resourceList.buildRows(&m)
	m.resourceList.setSize(20, 10)
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)

	m.resourceList.applyFilter(&m, "running")
	if got := m.resourceList.tbl.Rows(); len(got) != 0 {
		t.Fatalf("rows with State hidden = %#v, want none", got)
	}

	m.resourceList.columnOffset = 1
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)
	if got := m.resourceList.tbl.Rows(); len(got) != 1 || got[0][0] != "beta" || got[0][1] != "running" {
		t.Fatalf("rows with State visible = %#v, want beta running", got)
	}
}

func TestResourceFilterSelectedRefUsesVisibleKey(t *testing.T) {
	m := browsingWithRows(t)

	m.resourceList.applyFilter(&m, "bucket-beta")

	ref := m.resourceList.selectedRef(&m)
	if ref.identifier != "bucket-beta" {
		t.Fatalf("selected ref = %#v, want bucket-beta", ref)
	}
}

func TestResourceFilterTitleShowsMatchCountAndFilterBadge(t *testing.T) {
	m := browsingWithRows(t)

	m.resourceList.applyFilter(&m, "bucket-beta")

	title := ansi.Strip(m.resourceListTitle())
	if !strings.Contains(title, "instance(east)[1]") {
		t.Fatalf("title = %q, want filtered match count", title)
	}
	if !strings.Contains(title, "</bucket-beta>") {
		t.Fatalf("title = %q, want filter badge", title)
	}
}

func TestResourcePanKeys(t *testing.T) {
	if !resourcePanLeftKey(keyPress('h', "h")) {
		t.Fatal("h should pan left")
	}
	if !resourcePanRightKey(keyPress('l', "l")) {
		t.Fatal("l should pan right")
	}
	if !resourcePanLeftKey(tea.KeyPressMsg{Code: tea.KeyLeft}) {
		t.Fatal("left should pan left")
	}
	if !resourcePanRightKey(tea.KeyPressMsg{Code: tea.KeyRight}) {
		t.Fatal("right should pan right")
	}
	if resourcePanLeftKey(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift}) {
		t.Fatal("shift+left should not pan left")
	}
	if resourcePanRightKey(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}) {
		t.Fatal("shift+right should not pan right")
	}
}

func columnTitles(cols []table.Column) []string {
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = col.Title
	}
	return out
}

func TestBuildResourceTable_RowsFromListProperties(t *testing.T) {
	cols, rows := buildResourceTable(100,
		[]string{"bucket-a", "bucket-b"},
		[]string{`{"Arn":"arn:a","State":"ready"}`, `{"Arn":"arn:b"}`},
		[]string{"Arn", "State"},
		nil,
	)

	wantCols := []table.Column{
		{Title: "Identifier", Width: 12},
		{Title: "Arn", Width: 44},
		{Title: "State", Width: 44},
	}
	wantRows := []table.Row{
		{"bucket-a", "arn:a", "ready"},
		{"bucket-b", "arn:b", ""},
	}
	if !reflect.DeepEqual(cols, wantCols) {
		t.Fatalf("columns = %#v, want %#v", cols, wantCols)
	}
	if !reflect.DeepEqual(rows, wantRows) {
		t.Fatalf("rows = %#v, want %#v", rows, wantRows)
	}
}

func TestBuildResourceTable_CachedDetailOverridesListProperties(t *testing.T) {
	_, rows := buildResourceTable(100,
		[]string{"bucket-a", "bucket-b"},
		[]string{`{"Arn":"list-a","State":"old"}`, `{"Arn":"list-b","State":"list-only"}`},
		[]string{"Arn", "State"},
		func(id string) (string, bool) {
			if id == "bucket-a" {
				return `{"Arn":"detail-a","State":"fresh"}`, true
			}
			return "", false
		},
	)

	want := []table.Row{
		{"bucket-a", "detail-a", "fresh"},
		{"bucket-b", "list-b", "list-only"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v, want %#v", rows, want)
	}
}

func TestResourceListMetadataColumnsFromSingleRegionScope(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.resourceList.cols = []string{resourceColumnAccountID, resourceColumnRegion, "Arn"}
	m.resourceList.reset()

	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"arn:a"}`},
	))

	want := table.Row{"bucket-a", "111111111111", "us-east-1", "arn:a"}
	if got := m.resourceList.rows[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("row = %#v, want %#v", got, want)
	}
}

func TestBuildResourceRowWithOriginMetadataColumns(t *testing.T) {
	row := buildResourceRowWithOrigin(
		"bucket-a",
		`{"Arn":"arn:a"}`,
		[]string{resourceColumnAccountID, resourceColumnRegion, "Arn"},
		nil,
		groupOrigin{AccountID: "222222222222", Region: "us-west-2"},
	)

	want := table.Row{"bucket-a", "222222222222", "us-west-2", "arn:a"}
	if !reflect.DeepEqual(row, want) {
		t.Fatalf("row = %#v, want %#v", row, want)
	}
}

func TestBuildResourceTable_EmptyRowsStillBuildsColumns(t *testing.T) {
	cols, rows := buildResourceTable(40, nil, nil, []string{"Arn"}, nil)

	wantCols := []table.Column{
		{Title: "Identifier", Width: 12},
		{Title: "Arn", Width: 28},
	}
	if !reflect.DeepEqual(cols, wantCols) {
		t.Fatalf("columns = %#v, want %#v", cols, wantCols)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %#v, want empty", rows)
	}
}

func TestBuildResourceTable_MissingListPropertyKeepsRowShape(t *testing.T) {
	_, rows := buildResourceTable(100,
		[]string{"bucket-a"},
		nil,
		[]string{"Arn", "State"},
		nil,
	)

	want := []table.Row{{"bucket-a", "", ""}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v, want %#v", rows, want)
	}
}

func TestBuildResourceColumns_ContentAwareIdentifierWidth(t *testing.T) {
	cols := buildResourceColumns(100, []string{"Arn"}, "short", "a-very-long-resource-identifier-that-exceeds-the-soft-cap")
	want := []table.Column{
		{Title: "Identifier", Width: 40},
		{Title: "Arn", Width: 60},
	}
	if !reflect.DeepEqual(cols, want) {
		t.Fatalf("columns = %#v, want %#v", cols, want)
	}
}

// TestBuildResourceColumns_Invariants sweeps a grid of widths/column counts and
// asserts the header and property-column floors hold. When the available width
// can satisfy both floors, the arithmetic must not overshoot.
func TestBuildResourceColumns_Invariants(t *testing.T) {
	for _, w := range []int{1, 8, 20, 40, 80, 100, 200, 500} {
		for n := 0; n <= 6; n++ {
			cols := make([]string, n)
			for i := range cols {
				cols[i] = "c"
			}
			got := buildResourceColumns(w, cols)
			if len(got) != n+1 {
				t.Fatalf("w=%d n=%d: got %d columns, want %d", w, n, len(got), n+1)
			}
			if got[0].Title != "Identifier" {
				t.Errorf("w=%d n=%d: first column is %q, want Identifier", w, n, got[0].Title)
			}
			if n == 0 {
				continue
			}
			idW := got[0].Width
			if idW < len("Identifier") {
				t.Errorf("w=%d n=%d: idW=%d violates the Identifier header floor", w, n, idW)
			}
			total := idW
			for _, c := range got[1:] {
				if c.Width < 8 {
					t.Errorf("w=%d n=%d: per-col width %d violates the 8 floor", w, n, c.Width)
				}
				total += c.Width
			}
			if w >= idW+n*8 && total > w {
				t.Errorf("w=%d n=%d: total width %d exceeds %d even though floors fit", w, n, total, w)
			}
		}
	}
}
