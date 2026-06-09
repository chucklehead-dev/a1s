package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func spaceKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
}

func ctrlSpaceKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl}
}

func ctrlBackslashKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl}
}

func TestResourceListSpaceTogglesCurrentRowMark(t *testing.T) {
	m := browsingWithRows(t)

	m = drive(m, spaceKey())

	if got := m.resourceList.markCount(); got != 1 {
		t.Fatalf("mark count = %d, want 1", got)
	}
	if got := m.resourceList.rows[0][0]; got != "*" {
		t.Fatalf("mark cell = %q, want *", got)
	}
	if got := m.resourceList.statusLine(&m); !strings.Contains(got, "1 marked") {
		t.Fatalf("statusLine = %q, want marked count", got)
	}

	m = drive(m, spaceKey())

	if got := m.resourceList.markCount(); got != 0 {
		t.Fatalf("mark count after toggle off = %d, want 0", got)
	}
	if got := m.resourceList.rows[0][0]; got != sampleIDs[0] {
		t.Fatalf("first cell after clearing last mark = %q, want identifier", got)
	}
}

func TestResourceListMarkPreservesScrolledViewport(t *testing.T) {
	m := resourceListWithManyRows(t, 30)
	m.resourceList.tbl.SetSize(80, 8)
	m.resourceList.tbl.SetCursor(0)
	for i := 0; i < 18; i++ {
		m = step(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	for i := 0; i < 2; i++ {
		m = step(m, tea.KeyPressMsg{Code: tea.KeyUp})
	}
	beforeView := m.resourceList.tbl.View()
	beforeTop := firstVisibleIdentifier(t, beforeView, 30)

	m = drive(m, spaceKey())
	afterView := m.resourceList.tbl.View()

	if afterTop := firstVisibleIdentifier(t, afterView, 30); afterTop != beforeTop {
		t.Fatalf("top visible row = %d, want preserved %d\nbefore:\n%s\nafter:\n%s", afterTop, beforeTop, beforeView, afterView)
	}
	if selected := resourceID(16); !strings.Contains(afterView, selected) {
		t.Fatalf("selected row %q is not visible after marking:\n%s", selected, afterView)
	}
}

func TestResourceListCtrlSpaceMarksRangeFromNearestMarkedRow(t *testing.T) {
	m := browsingWithRows(t)
	m = drive(m, spaceKey())
	m.resourceList.tbl.SetCursor(2)

	m = drive(m, ctrlSpaceKey())

	if got := m.resourceList.markCount(); got != 3 {
		t.Fatalf("mark count = %d, want 3", got)
	}
	for i := 0; i < 3; i++ {
		if got := m.resourceList.rows[i][0]; got != "*" {
			t.Fatalf("row %d mark cell = %q, want *", i, got)
		}
	}
}

func resourceListWithManyRows(t *testing.T, n int) model {
	t.Helper()
	m := browsing(t)
	m.resourceList.cols = nil
	m.resourceList.ids = make([]string, n)
	m.resourceList.scopes = make([]browseScope, n)
	m.resourceList.listProps = make([]string, n)
	for i := 0; i < n; i++ {
		m.resourceList.ids[i] = resourceID(i)
		m.resourceList.scopes[i] = m.browseScope()
		m.resourceList.listProps[i] = "{}"
	}
	m.resourceList.rows = m.resourceList.buildRows(&m)
	m.resourceList.setSize(80, 8)
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)
	return m
}

func resourceID(i int) string {
	return fmt.Sprintf("bucket-%02d", i)
}

func firstVisibleIdentifier(t *testing.T, view string, n int) int {
	t.Helper()
	for i := 0; i < n; i++ {
		if strings.Contains(view, resourceID(i)) {
			return i
		}
	}
	t.Fatalf("no resource identifier visible in:\n%s", view)
	return -1
}

func TestResourceListCtrlBackslashClearsMarks(t *testing.T) {
	m := browsingWithRows(t)
	m = drive(m, spaceKey())
	m.resourceList.tbl.SetCursor(1)
	m = drive(m, spaceKey())

	m = drive(m, ctrlBackslashKey())

	if got := m.resourceList.markCount(); got != 0 {
		t.Fatalf("mark count after clear = %d, want 0", got)
	}
	if got := m.resourceList.rows[0][0]; got != sampleIDs[0] {
		t.Fatalf("first cell after clear = %q, want identifier", got)
	}
}

func TestResourceMarksAreOriginScopedForDuplicateIdentifiers(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.resourceList.cols = []string{"Name"}
	east := resourceContextBrowseScope(config.RegionScopeID("east"))
	west := resourceContextBrowseScope(config.RegionScopeID("west"))
	m.resourceList.ids = []string{"shared-id", "shared-id"}
	m.resourceList.scopes = []browseScope{east, west}
	m.resourceList.listProps = []string{`{"Name":"east"}`, `{"Name":"west"}`}
	m.resourceList.rows = m.resourceList.buildRows(&m)
	m.resourceList.setTable(&m, m.resourceList.columns(), m.resourceList.rows)
	m.resourceList.tbl.SetCursor(0)

	m = drive(m, spaceKey())
	m.resourceList.tbl.SetCursor(1)
	m = drive(m, spaceKey())

	if got := m.resourceList.markCount(); got != 2 {
		t.Fatalf("mark count = %d, want both duplicate-origin rows marked", got)
	}
	for _, ref := range []resourceRef{
		{scope: east, identifier: "shared-id"},
		{scope: west, identifier: "shared-id"},
	} {
		if !m.resourceList.tbl.Marked(ref) {
			t.Fatalf("missing mark for %#v", ref)
		}
	}
}
