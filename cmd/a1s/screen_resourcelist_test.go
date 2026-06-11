package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
)

func TestResourceFilterMatchesVisibleColumnsOnly(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.browse.List.Cols = []string{"Arn", "State"}
	m.browse.List.IDs = []string{"alpha", "beta"}
	m.browse.List.Scopes = []browseScope{m.browseScope(), m.browseScope()}
	m.browse.List.ListProps = []string{
		`{"Arn":"arn:aws:test::alpha","State":"stopped"}`,
		`{"Arn":"arn:aws:test::beta","State":"running"}`,
	}
	m.browse.List.SetSize(20, 10)
	m.browse.List.RebuildAllRows(&m)

	m.browse.List.ApplyFilter(&m, "running")
	if got := m.browse.List.Tbl.Rows(); len(got) != 0 {
		t.Fatalf("rows with State hidden = %#v, want none", got)
	}

	m.browse.List.ColumnOffset = 1
	m.browse.List.RebuildAllRows(&m)
	if got := m.browse.List.Tbl.Rows(); len(got) != 1 || got[0][0] != "beta" || got[0][1] != "running" {
		t.Fatalf("rows with State visible = %#v, want beta running", got)
	}
}

func TestResourceFilterSelectedRefUsesVisibleKey(t *testing.T) {
	m := browsingWithRows(t)

	m.browse.List.ApplyFilter(&m, "bucket-beta")

	ref := m.browse.List.SelectedRef(&m)
	if ref.Identifier != "bucket-beta" {
		t.Fatalf("selected ref = %#v, want bucket-beta", ref)
	}
}

func TestResourceFilterRegexErrorSurfacesInStatus(t *testing.T) {
	m := browsingWithRows(t)

	_ = m.applyResourceFilter("re:[")

	if !strings.HasPrefix(m.status, "⚠ filter:") {
		t.Fatalf("status = %q, want regex compile error", m.status)
	}
	if got := len(m.browse.List.Tbl.Rows()); got != 3 {
		t.Fatalf("rows = %d, want all 3 shown while the regex is invalid (filter inert)", got)
	}

	// A now-valid pattern applies and clears the error status.
	_ = m.applyResourceFilter("re:beta$")

	if m.status != "" {
		t.Fatalf("status = %q, want cleared after the regex compiles", m.status)
	}
	if got := len(m.browse.List.Tbl.Rows()); got != 1 {
		t.Fatalf("rows = %d, want 1 regex match", got)
	}
}

func TestResourceFilterInverseAndFuzzyModes(t *testing.T) {
	m := browsingWithRows(t)

	m.browse.List.ApplyFilter(&m, "!bucket-beta")
	if got := len(m.browse.List.Tbl.Rows()); got != 2 {
		t.Fatalf("inverse rows = %d, want 2 (complement of the beta match)", got)
	}

	m.browse.List.ApplyFilter(&m, "~bga")
	rows := m.browse.List.Tbl.Rows()
	if len(rows) != 1 || rows[0][0] != "bucket-gamma" {
		t.Fatalf("fuzzy rows = %#v, want bucket-gamma only", rows)
	}
}

func TestResourceFilterTitleShowsMatchCountAndFilterBadge(t *testing.T) {
	m := browsingWithRows(t)

	m.browse.List.ApplyFilter(&m, "bucket-beta")

	title := ansi.Strip(m.resourceListTitle())
	if !strings.Contains(title, "instance(east)[1]") {
		t.Fatalf("title = %q, want filtered match count", title)
	}
	if !strings.Contains(title, "</bucket-beta>") {
		t.Fatalf("title = %q, want filter badge", title)
	}
}

func TestResourcePanKeys(t *testing.T) {
	if !browse.PanLeftKey(keyPress('h', "h")) {
		t.Fatal("h should pan left")
	}
	if !browse.PanRightKey(keyPress('l', "l")) {
		t.Fatal("l should pan right")
	}
	if !browse.PanLeftKey(tea.KeyPressMsg{Code: tea.KeyLeft}) {
		t.Fatal("left should pan left")
	}
	if !browse.PanRightKey(tea.KeyPressMsg{Code: tea.KeyRight}) {
		t.Fatal("right should pan right")
	}
	if browse.PanLeftKey(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift}) {
		t.Fatal("shift+left should not pan left")
	}
	if browse.PanRightKey(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}) {
		t.Fatal("shift+right should not pan right")
	}
}

func TestResourceListMetadataColumnsFromSingleRegionScope(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.browse.List.Cols = []string{browse.ColumnAccountID, browse.ColumnRegion, "Arn"}
	m.browse.List.Reset()

	m = step(m, pageMsg(m,
		[]string{"bucket-a"},
		[]string{`{"Arn":"arn:a"}`},
	))

	want := table.Row{"bucket-a", "111111111111", "us-east-1", "arn:a"}
	if got := m.browse.List.Rows[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("row = %#v, want %#v", got, want)
	}
}
