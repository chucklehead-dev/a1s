package main

// Resource-list local sorting: digit-key dispatch through Update, the
// 3-state cycle's persistence into the view definition, restore on view
// open, and re-application as pages land. The pure sort math (permutation,
// stability, comparator) is property-tested in internal/app/browse.

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// TestListSortDigit_CyclePersists drives the real key dispatch: plain digit
// presses on the resource list cycle the addressed column asc → desc →
// cleared, persisting each state into the active type's view definition.
func TestListSortDigit_CyclePersists(t *testing.T) {
	m := browsingWithRows(t) // Cols = [Arn]; digit 2 addresses Arn

	m = step(m, hotkey('2'))
	if got := m.cfg.View(m.aws.typeName).SortColumn; got != "Arn:asc" {
		t.Fatalf("after first press, persisted sortColumn = %q, want Arn:asc", got)
	}
	if m.browse.List.SortColumn != "Arn" || m.browse.List.SortDesc {
		t.Fatalf("after first press, live sort = (%q, desc=%v)", m.browse.List.SortColumn, m.browse.List.SortDesc)
	}

	m = step(m, hotkey('2'))
	if got := m.cfg.View(m.aws.typeName).SortColumn; got != "Arn:desc" {
		t.Fatalf("after second press, persisted sortColumn = %q, want Arn:desc", got)
	}

	m = step(m, hotkey('2'))
	if got := m.cfg.View(m.aws.typeName).SortColumn; got != "" {
		t.Fatalf("after third press, persisted sortColumn = %q, want cleared", got)
	}
	if m.browse.List.SortColumn != "" {
		t.Fatalf("after third press, live sort = %q, want cleared", m.browse.List.SortColumn)
	}

	// Digit 1 addresses the Identifier column.
	m = step(m, hotkey('1'))
	if got := m.cfg.View(m.aws.typeName).SortColumn; got != "Identifier:asc" {
		t.Fatalf("digit 1 persisted sortColumn = %q, want Identifier:asc", got)
	}

	// A digit beyond the visible columns is a no-op (state unchanged).
	m = step(m, hotkey('9'))
	if got := m.cfg.View(m.aws.typeName).SortColumn; got != "Identifier:asc" {
		t.Fatalf("out-of-range digit changed persisted sortColumn to %q", got)
	}
}

// TestListSortDigit_ReordersDisplayedRows confirms the displayed row order is
// the stable sorted permutation and that a later page re-applies it.
func TestListSortDigit_ReordersDisplayedRows(t *testing.T) {
	m := browsingWithRows(t) // arrival: bucket-alpha, bucket-beta, bucket-gamma

	// Sort by Identifier descending: gamma, beta, alpha.
	m = drive(m, hotkey('1'), hotkey('1'))
	rows := m.browse.List.Tbl.Rows()
	if len(rows) != 3 || rows[0][0] != "bucket-gamma" || rows[2][0] != "bucket-alpha" {
		t.Fatalf("desc rows = %v, want gamma..alpha", rows)
	}

	// A newly-arrived page slots into the SORTED projection immediately,
	// while the arrival-ordered backing arrays just append.
	m = step(m, pageMsg(m, []string{"bucket-delta"}, []string{`{"BucketName":"bucket-delta"}`}))
	rows = m.browse.List.Tbl.Rows()
	if len(rows) != 4 || rows[0][0] != "bucket-gamma" || rows[1][0] != "bucket-delta" {
		t.Fatalf("post-page rows = %v, want gamma, delta, beta, alpha", rows)
	}
	if got := m.browse.List.IDs[3]; got != "bucket-delta" {
		t.Fatalf("backing IDs reordered: %v", m.browse.List.IDs)
	}
}

// TestStartResourceList_RestoresSavedSort: the persisted sortColumn is
// restored when the view opens, and a saved column outside the current
// selection is ignored (arrival order) rather than an error.
func TestStartResourceList_RestoresSavedSort(t *testing.T) {
	m := browsing(t)

	m.cfg.SetView(m.aws.typeName, config.View{Columns: []string{"Arn"}, SortColumn: "Arn:desc"})
	_ = m.startResourceList()
	if m.browse.List.SortColumn != "Arn" || !m.browse.List.SortDesc {
		t.Fatalf("restored sort = (%q, desc=%v), want (Arn, desc)", m.browse.List.SortColumn, m.browse.List.SortDesc)
	}

	m.cfg.SetView(m.aws.typeName, config.View{Columns: []string{"Arn"}, SortColumn: "NotSelected:asc"})
	_ = m.startResourceList()
	if m.browse.List.SortColumn != "" {
		t.Fatalf("unselected saved sort should be ignored, got %q", m.browse.List.SortColumn)
	}
}

// TestListSortDigit_FilterPromptSwallowsDigits: while the filter prompt
// overlay is focused, digits are text entry, not sort hotkeys.
func TestListSortDigit_FilterPromptSwallowsDigits(t *testing.T) {
	m := browsingWithRows(t)
	m = step(m, hotkey('/')) // open the filter prompt overlay
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want overlayResourceFilter", m.overlay)
	}
	m = step(m, hotkey('2'))
	if m.browse.List.SortColumn != "" {
		t.Fatalf("digit under filter prompt set sort %q", m.browse.List.SortColumn)
	}
	if got := m.cfg.View(m.aws.typeName).SortColumn; got != "" {
		t.Fatalf("digit under filter prompt persisted %q", got)
	}
}
