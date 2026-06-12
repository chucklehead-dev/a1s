package contexts

// Tests for the `types` context table (TableTypes): catalogue sorting, the `/`
// picker filter, Faint derivation from the active scope, and enter-on-row
// routing through the Host's SelectType in both the scope-active and no-scope
// outcomes. Rows are injected via the fakeHost's TypeCatalog — no AWS calls.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// typesTableFixture opens the types table over a fakeHost whose TypeCatalog
// returns the given rows, sized so the inner table has height.
func typesTableFixture(t *testing.T, rows []TypeRow) (*Component, *fakeHost) {
	t.Helper()
	c, h := newContextsFixture(config.Config{}, config.Creds{})
	h.typeCatalog = rows
	_ = c.open(h, TableTypes)
	c.SetTableSize(100, 20)
	return c, h
}

func TestTypesTableSortsByName(t *testing.T) {
	// Supplied out of order; the table sorts by type name.
	c, _ := typesTableFixture(t, []TypeRow{
		{Name: "AWS::SQS::Queue"},
		{Name: "AWS::EC2::Instance"},
		{Name: "AWS::Lambda::Function"},
	})
	want := []string{"AWS::EC2::Instance", "AWS::Lambda::Function", "AWS::SQS::Queue"}
	if len(c.Table.TypeRows) != len(want) {
		t.Fatalf("TypeRows = %d, want %d", len(c.Table.TypeRows), len(want))
	}
	for i, name := range want {
		if c.Table.TypeRows[i].Name != name {
			t.Errorf("TypeRows[%d] = %q, want %q", i, c.Table.TypeRows[i].Name, name)
		}
	}
}

func TestTypesTableOperationsAndMutabilityEncoding(t *testing.T) {
	cases := []struct {
		provisioning   string
		wantOps        string
		wantMutability string
	}{
		{"FULLY_MUTABLE", "LRCUD", "mutable"},
		{"IMMUTABLE", "LRC-D", "immutable"},
		{"NON_PROVISIONABLE", "LR---", "read-only"},
		{"", "LR???", "unknown"},
	}
	for _, tc := range cases {
		row := TypeRow{ProvisioningType: tc.provisioning}
		if got := row.operationsCell(); got != tc.wantOps {
			t.Errorf("operationsCell(%q) = %q, want %q", tc.provisioning, got, tc.wantOps)
		}
		if got := row.mutabilityCell(); got != tc.wantMutability {
			t.Errorf("mutabilityCell(%q) = %q, want %q", tc.provisioning, got, tc.wantMutability)
		}
	}
}

func TestTypesTableStatusCell(t *testing.T) {
	cases := map[string]string{"": "live", "LIVE": "live", "DEPRECATED": "deprecated"}
	for in, want := range cases {
		if got := (TypeRow{Status: in}).statusCell(); got != want {
			t.Errorf("statusCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTypesTableFaintDerivation(t *testing.T) {
	// ScopeActive=false never dims; ScopeActive=true dims only the type enabled
	// nowhere in scope.
	if (TypeRow{ScopeActive: false, EnabledInScope: false}).faint() {
		t.Error("no active scope must never be faint")
	}
	if (TypeRow{ScopeActive: true, EnabledInScope: true}).faint() {
		t.Error("enabled-in-scope type must not be faint")
	}
	if !(TypeRow{ScopeActive: true, EnabledInScope: false}).faint() {
		t.Error("scope active + not enabled must be faint")
	}
}

func TestTypesTableFaintAppliesDimStyleToRows(t *testing.T) {
	// Row 0 (enabled) renders its plain name; row 1 (not enabled) renders the
	// dim-styled name. Color output is environment-dependent (the goldens strip
	// it), so assert against the same Dim.Render the renderer uses rather than a
	// literal escape: the enabled cell must equal the plain name and the faint
	// cell must equal the dimmed name.
	c, _ := typesTableFixture(t, []TypeRow{
		{Name: "AWS::EC2::Instance", ProvisioningType: "FULLY_MUTABLE", EnabledInScope: true, ScopeActive: true},
		{Name: "AWS::SQS::Queue", ProvisioningType: "FULLY_MUTABLE", EnabledInScope: false, ScopeActive: true},
	})
	rows := c.Table.Tbl.Rows()
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0][0] != "AWS::EC2::Instance" {
		t.Errorf("enabled row name = %q, want plain", rows[0][0])
	}
	wantFaint := c.Session.Styles.Dim.Render("AWS::SQS::Queue")
	if rows[1][0] != wantFaint {
		t.Errorf("faint row name = %q, want dim-styled %q", rows[1][0], wantFaint)
	}
	// When no color profile is active the two render identically; guard that the
	// faint path is at least distinguished by intent (the derivation test covers
	// the boolean).
	if !c.Table.TypeRows[1].faint() {
		t.Error("second row should be derived faint")
	}
}

func TestTypesTableFilterNarrowsRows(t *testing.T) {
	c, h := typesTableFixture(t, []TypeRow{
		{Name: "AWS::EC2::Instance"},
		{Name: "AWS::EC2::SecurityGroup"},
		{Name: "AWS::SQS::Queue"},
	})
	if got := len(c.Table.Tbl.Rows()); got != 3 {
		t.Fatalf("rows before filter = %d, want 3", got)
	}
	// Open the filter and type "ec2": only the two EC2 types survive.
	c.update(h, keyRune('/'))
	for _, r := range "ec2" {
		c.update(h, keyRune(r))
	}
	if got := len(c.Table.Tbl.Rows()); got != 2 {
		t.Fatalf("rows after /ec2 = %d, want 2", got)
	}
	if !c.TableTextEntryFocused() {
		t.Error("open filter must report text-entry focus")
	}
	// Commit the filter: rows stay narrowed, entry closes.
	c.update(h, keyCode(tea.KeyEnter))
	if c.Table.TypeFilter.Active() {
		t.Error("committed filter must close the entry")
	}
	if got := len(c.Table.Tbl.Rows()); got != 2 {
		t.Fatalf("rows after commit = %d, want 2", got)
	}
}

func TestTypesTableFilterEscClearsThenCloses(t *testing.T) {
	c, h := typesTableFixture(t, []TypeRow{
		{Name: "AWS::EC2::Instance"},
		{Name: "AWS::SQS::Queue"},
	})
	c.update(h, keyRune('/'))
	for _, r := range "ec2" {
		c.update(h, keyRune(r))
	}
	if got := len(c.Table.Tbl.Rows()); got != 1 {
		t.Fatalf("rows after /ec2 = %d, want 1", got)
	}
	// First esc clears the live query (entry stays open); all rows restore.
	c.update(h, keyCode(tea.KeyEsc))
	if !c.Table.TypeFilter.Active() {
		t.Error("first esc must keep the filter entry open")
	}
	if got := len(c.Table.Tbl.Rows()); got != 2 {
		t.Fatalf("rows after first esc = %d, want 2", got)
	}
	// Second esc closes the filter entry entirely.
	c.update(h, keyCode(tea.KeyEsc))
	if c.Table.TypeFilter.Active() {
		t.Error("second esc must close the filter entry")
	}
}

func TestTypesTableEnterRoutesThroughSelectType(t *testing.T) {
	c, h := typesTableFixture(t, []TypeRow{
		{Name: "AWS::EC2::Instance"},
		{Name: "AWS::SQS::Queue"},
	})
	// Cursor on the second (sorted) row, then enter selects that type.
	c.Table.Tbl.SetCursor(1)
	c.update(h, keyCode(tea.KeyEnter))
	if len(h.selectedTypes) != 1 || h.selectedTypes[0] != "AWS::SQS::Queue" {
		t.Fatalf("SelectType calls = %v, want [AWS::SQS::Queue]", h.selectedTypes)
	}
}

func TestTypesTableEnterRoutesThroughFilteredProjection(t *testing.T) {
	// With a filter active, enter resolves the type through the visible cursor,
	// not the underlying TypeRows index — so the no-scope and scope-active
	// outcomes both target the row the user actually sees.
	c, h := typesTableFixture(t, []TypeRow{
		{Name: "AWS::EC2::Instance"},
		{Name: "AWS::Lambda::Function"},
		{Name: "AWS::SQS::Queue"},
	})
	c.update(h, keyRune('/'))
	for _, r := range "sqs" {
		c.update(h, keyRune(r))
	}
	c.update(h, keyCode(tea.KeyEnter)) // commit filter
	c.Table.Tbl.SetCursor(0)           // the single visible (SQS) row
	c.update(h, keyCode(tea.KeyEnter)) // select
	if len(h.selectedTypes) != 1 || h.selectedTypes[0] != "AWS::SQS::Queue" {
		t.Fatalf("SelectType calls = %v, want [AWS::SQS::Queue]", h.selectedTypes)
	}
}

func TestTypesTableEnterEmptyCatalogNoOp(t *testing.T) {
	c, h := typesTableFixture(t, nil)
	c.update(h, keyCode(tea.KeyEnter))
	if len(h.selectedTypes) != 0 {
		t.Fatalf("SelectType on empty catalogue should no-op, got %v", h.selectedTypes)
	}
}

func TestTypesTableDeleteSwallowed(t *testing.T) {
	// The types table is read-only: delete (ctrl+d) must not open the
	// scope-delete prompt.
	c, h := typesTableFixture(t, []TypeRow{{Name: "AWS::EC2::Instance"}})
	c.update(h, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if c.Table.Mode != TableModeTable {
		t.Fatalf("delete must keep base mode, got %v", c.Table.Mode)
	}
}

func TestTypesTableTitleAndCount(t *testing.T) {
	c, _ := typesTableFixture(t, []TypeRow{
		{Name: "AWS::EC2::Instance"},
		{Name: "AWS::SQS::Queue"},
	})
	if got := c.Table.Title(); got != "types" {
		t.Errorf("Title() = %q, want \"types\"", got)
	}
	if got := c.Table.RowCount(); got != 2 {
		t.Errorf("RowCount() = %d, want 2", got)
	}
}
