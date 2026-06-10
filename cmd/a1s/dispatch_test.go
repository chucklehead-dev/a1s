package main

// Routing state-machine tests: they exercise the parts of Update that the golden
// (rendering) and per-screen behavior tests don't — the global-key → overlay
// dispatch, esc teardown, the textEntryFocused() hotkey suppression, and the
// stale-result drop — driven synchronously through drive()/step() with every Cmd
// discarded (no message pump, no goroutines). These assert state transitions, not
// rendered frames, so they live here rather than in the golden suite.

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// browsing builds a model parked on the resource list with a full scope, the
// state from which browser hotkeys are live.
func browsing(t *testing.T) model {
	t.Helper()
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.overlay = overlayNone
	return m
}

// browsingWithRows is browsing() with a page of sample rows loaded and the cursor
// placed on the first row, so hotkeys whose dispatch needs a selected list row
// can run against a stable target. A fresh page leaves the table cursor at -1 in
// the harness because no navigation has occurred.
func browsingWithRows(t *testing.T) model {
	t.Helper()
	m := browsing(t)
	m.resourceList.reset()
	m = step(m, samplePageMsg(m))
	m.resourceList.tbl.SetCursor(0)
	return m
}

// hotkey builds a printable single-char KeyPressMsg the way the runtime delivers
// one (Code rune + Text), so msg.String() matches the binding keys in keys.go.
// Mirrors keyPress in screen_columns_test.go.
func hotkey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func TestOIsNotAGlobalBrowserHotkey(t *testing.T) {
	m := browsingWithRows(t)

	_, handled := m.handleGlobalKeys(hotkey('o'))

	if handled {
		t.Fatal("'o' should not be handled as a global browser hotkey")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none", m.overlay)
	}
}

func TestColonHotkeyOpensCommandPaletteOverlay(t *testing.T) {
	m := drive(browsing(t), hotkey(':'))

	if m.overlay != overlayTypePalette {
		t.Errorf("overlay = %v, want command palette", m.overlay)
	}
	if m.state != screenResourceList {
		t.Errorf("state = %v, want screenResourceList", m.state)
	}
}

func TestSlashHotkeyOpensResourceFilterPrompt(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('/'))

	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want resource filter", m.overlay)
	}
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want screenResourceList", m.state)
	}
	out := frame(m)
	if !strings.Contains(out, "🍖/ _") {
		t.Fatalf("frame missing filter prompt:\n%s", out)
	}
	if got := m.shellStyles().PromptBorderColor; got != filterFrameColor {
		t.Fatalf("filter prompt border = %q, want %q", got, filterFrameColor)
	}
	if !strings.Contains(out, sampleIDs[0]) {
		t.Fatalf("filter prompt should render over resource table:\n%s", out)
	}
}

func TestResourceFilterPromptDebouncesTypedQuery(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('/'), hotkey('b'))
	if m.overlay != overlayResourceFilter {
		t.Fatalf("overlay = %v, want resource filter", m.overlay)
	}
	if got := m.resourceFilter.prompt.Value(); got != "b" {
		t.Fatalf("prompt value = %q, want b", got)
	}
	if got := m.resourceList.filterQuery; got != "" {
		t.Fatalf("filter applied before debounce: %q", got)
	}

	m = step(m, resourceFilterDebouncedMsg{seq: m.resourceFilter.seq, query: "bucket-beta"})

	if got := m.resourceList.filterQuery; got != "bucket-beta" {
		t.Fatalf("filter query = %q, want bucket-beta", got)
	}
	if got := m.resourceList.tbl.Rows(); len(got) != 1 || got[0][0] != "bucket-beta" {
		t.Fatalf("filtered rows = %#v, want bucket-beta only", got)
	}
}

func TestResourceFilterIgnoresStaleDebounce(t *testing.T) {
	m := browsingWithRows(t)
	m.resourceFilter.seq = 2

	m = step(m, resourceFilterDebouncedMsg{seq: 1, query: "bucket-beta"})
	if got := m.resourceList.filterQuery; got != "" {
		t.Fatalf("stale debounce applied filter %q", got)
	}
	if got := len(m.resourceList.tbl.Rows()); got != len(sampleIDs) {
		t.Fatalf("rows after stale debounce = %d, want %d", got, len(sampleIDs))
	}

	m = step(m, resourceFilterDebouncedMsg{seq: 2, query: "bucket-beta"})
	if got := m.resourceList.filterQuery; got != "bucket-beta" {
		t.Fatalf("latest debounce filter = %q, want bucket-beta", got)
	}
	if got := m.resourceList.tbl.Rows(); len(got) != 1 || got[0][0] != "bucket-beta" {
		t.Fatalf("filtered rows = %#v, want bucket-beta only", got)
	}
}

func TestPaletteRoutesSubsequentKeyToOverlay(t *testing.T) {
	m := drive(browsing(t), hotkey(':'))
	if m.overlay != overlayTypePalette {
		t.Fatalf("overlay = %v, want command palette", m.overlay)
	}

	m = drive(m, hotkey('s'))

	if m.overlay != overlayTypePalette {
		t.Errorf("overlay = %v, want command palette to remain open while filtering", m.overlay)
	}
	if got := m.resourceType.prompt.Value(); got != "s" {
		t.Errorf("prompt = %q, want typed key routed to command prompt", got)
	}
}

func TestEscLeavesContextTableScreen(t *testing.T) {
	m := browsing(t)
	_ = m.openContextTable(contextTableCredentials)
	if m.overlay != overlayNone || m.state != screenContextTable {
		t.Fatalf("setup state/overlay = %v/%v, want context table screen", m.state, m.overlay)
	}

	m = drive(m, tea.KeyPressMsg{Code: tea.KeyEscape})

	if m.overlay != overlayNone {
		t.Errorf("overlay = %v, want overlayNone", m.overlay)
	}
	if m.state != screenResourceList {
		t.Errorf("state = %v, want screenResourceList", m.state)
	}
}

func TestColonHotkeyOpensCommandPaletteFromContextTable(t *testing.T) {
	m := browsing(t)
	_ = m.openContextTable(contextTableCredentials)

	m = drive(m, hotkey(':'))

	if m.overlay != overlayTypePalette {
		t.Fatalf("overlay = %v, want command palette", m.overlay)
	}
	if m.state != screenContextTable {
		t.Fatalf("state = %v, want context table beneath palette", m.state)
	}
}

func TestColonHotkeyBlockedInContextTableModal(t *testing.T) {
	m := browsing(t)
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.mode = contextTableModeSSORegistrationModal

	m = drive(m, hotkey(':'))

	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none while modal active", m.overlay)
	}
	if m.state != screenContextTable {
		t.Fatalf("state = %v, want context table", m.state)
	}
}

func TestHeaderActionsHideCommandShortcut(t *testing.T) {
	m := browsing(t)
	for _, row := range m.headerActions() {
		if strings.Contains(row, "command") {
			t.Fatalf("header action row exposed command shortcut: %q", row)
		}
	}
}

func TestResourceListHelpSplitPlacesNavigationInFooter(t *testing.T) {
	m := browsingWithRows(t)

	header := strings.Join(m.headerActions(), "\n")
	for _, want := range []string{"refresh", "columns", "prefetch", "save", "create", "edit", "delete", "YAML"} {
		if !strings.Contains(header, want) {
			t.Fatalf("header actions missing %q:\n%s", want, header)
		}
	}
	for _, notWant := range []string{"command", "mark", "range", "clear marks"} {
		if strings.Contains(header, notWant) {
			t.Fatalf("header actions exposed footer help %q:\n%s", notWant, header)
		}
	}

	footer := helpBindingText(m.activeHelpLayout().Footer)
	for _, want := range []string{"↑/↓/←/→ h/j/k/l scroll", "enter select", "esc back", ": command", "/ filter", "space mark", "ctrl+space range", "ctrl+\\ clear marks", "? help"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("footer missing %q:\n%s", want, footer)
		}
	}
	for _, notWant := range []string{"create", "edit", "delete", "YAML"} {
		if strings.Contains(footer, notWant) {
			t.Fatalf("footer exposed header action %q:\n%s", notWant, footer)
		}
	}
}

func helpBindingText(bindings []key.Binding) string {
	var out []string
	for _, b := range bindings {
		h := b.Help()
		if h.Key == "" || h.Desc == "" {
			continue
		}
		out = append(out, h.Key+" "+h.Desc)
	}
	out = append(out, "? help")
	return strings.Join(out, "\n")
}

func TestHeaderActionsAlignHotkeyAndDescriptionColumns(t *testing.T) {
	rows := formatHeaderActions([]headerAction{
		{key: "r", desc: "refresh"},
		{key: "P", desc: "prefetch"},
		{key: "ctrl+x", desc: "extended"},
		{key: "?", desc: "Help"},
	})
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	firstDesc := strings.Index(rows[0], "refresh")
	secondRowFirstDesc := strings.Index(rows[1], "extended")
	if firstDesc < 0 || firstDesc != secondRowFirstDesc {
		t.Fatalf("first action descriptions are not aligned: %q / %q", rows[0], rows[1])
	}
	secondLabel := strings.Index(rows[0], "<P>")
	secondRowSecondLabel := strings.Index(rows[1], "<?>")
	if secondLabel < 0 || secondLabel != secondRowSecondLabel {
		t.Fatalf("second action labels are not aligned: %q / %q", rows[0], rows[1])
	}
	secondDesc := strings.Index(rows[0], "prefetch")
	secondRowSecondDesc := strings.Index(rows[1], "Help")
	if secondDesc < 0 || secondDesc != secondRowSecondDesc {
		t.Fatalf("second action descriptions are not aligned: %q / %q", rows[0], rows[1])
	}
}

func TestCommandAndContextTableBreadcrumbsAreIsolated(t *testing.T) {
	m := browsing(t)
	m.state = screenResourceType
	if got := m.shellBreadcrumbs(); strings.Contains(got, "command") {
		t.Fatalf("command screen breadcrumb = %q, should not include command", got)
	}

	m = browsing(t)
	_ = m.openContextTable(contextTableCredentials)
	got := m.shellBreadcrumbs()
	if !strings.Contains(got, "credentials") {
		t.Fatalf("context table breadcrumb = %q, want credentials", got)
	}
	if strings.Contains(got, "AWS::") {
		t.Fatalf("context table breadcrumb retained resource type: %q", got)
	}
}

// TestStaleDetailResultDropped: a resourceDetailReadyMsg from a superseded
// generation must be dropped — neither the open detail view nor the list row may
// change. This is the gen guard in Update's resourceDetailReadyMsg handler,
// exercised here through the detail screen (TestStaleGenerationDropped covers the
// list-row side; this asserts the open viewport is untouched).
func TestStaleDetailResultDropped(t *testing.T) {
	m := browsing(t)
	m.gen = 5
	m.state = screenResourceDetail
	m.resourceDtl.reset("bucket-gamma") // identifier set, loaded=false, "loading…"
	before := m.resourceDtl.vp.View()

	// A successful result tagged with an OLD generation: had it not been dropped,
	// the !loaded detail view would have rendered the fresh JSON.
	m = drive(m, resourceDetailReadyMsg{
		stamp:      browseStamp{gen: m.gen - 1},
		identifier: "bucket-gamma",
		json:       `{"Arn":"arn:aws:s3:::bucket-gamma"}`,
	})

	if m.resourceDtl.loaded {
		t.Error("stale detail result marked the detail view loaded")
	}
	if got := m.resourceDtl.vp.View(); got != before {
		t.Errorf("stale detail result mutated the open detail view\nbefore:\n%s\nafter:\n%s", before, got)
	}
}

// TestStalePageResultDroppedViaUpdate: a resourcesPageMsg from a superseded
// generation (same type/scope, older gen — the in-flight page-fill that 'r'
// refresh leaves running) must be dropped. The list screen's gen guard is already
// unit-tested directly (TestStalePageGenerationDropped_List); the distinct value
// here is that it survives top-level routing — Update dispatches resourcesPageMsg
// to the screen handler even with no overlay, and the stale page is dropped end
// to end through drive(), not just when the screen.update is called by hand.
func TestStalePageResultDroppedViaUpdate(t *testing.T) {
	m := browsing(t)
	m.gen = 3
	m.resourceList.reset()
	before := len(m.resourceList.ids)

	stale := samplePageMsg(m)
	stale.stamp.gen = m.gen - 1 // superseded generation of the same type/scope

	m = drive(m, stale)

	if got := len(m.resourceList.ids); got != before {
		t.Errorf("stale page appended rows: ids = %d, want %d", got, before)
	}
	if !m.resourceList.loading {
		t.Error("stale page cleared the loading flag (it must be ignored entirely)")
	}
}
