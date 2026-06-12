package main

// Routing state-machine tests: they exercise the parts of Update that the golden
// (rendering) and per-screen behavior tests don't — the global-key → overlay
// dispatch, esc teardown, the textEntryFocused() hotkey suppression, and the
// stale-result drop — driven synchronously through drive()/step() with every Cmd
// discarded (no message pump, no goroutines). These assert state transitions, not
// rendered frames, so they live here rather than in the golden suite.

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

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
	if got := m.shellStyles().PromptBorderColor; got != m.styles.FilterFrame {
		t.Fatalf("filter prompt border = %q, want %q", got, m.styles.FilterFrame)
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
	if got := m.browse.Filter.Value(); got != "b" {
		t.Fatalf("prompt value = %q, want b", got)
	}
	if got := m.browse.List.FilterQuery; got != "" {
		t.Fatalf("filter applied before debounce: %q", got)
	}

	m = step(m, browse.FilterDebouncedMsg{Seq: m.browse.Filter.Seq(), Query: "bucket-beta"})

	if got := m.browse.List.FilterQuery; got != "bucket-beta" {
		t.Fatalf("filter query = %q, want bucket-beta", got)
	}
	if got := m.browse.List.Tbl.Rows(); len(got) != 1 || got[0][0] != "bucket-beta" {
		t.Fatalf("filtered rows = %#v, want bucket-beta only", got)
	}
}

func TestResourceFilterIgnoresStaleDebounce(t *testing.T) {
	m := browsingWithRows(t)
	// Each typed character bumps the debounce seq; type two so seq >= 2.
	m = drive(m, hotkey('/'), hotkey('x'), hotkey('y'))
	m = drive(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	cur := m.browse.Filter.Seq()

	m = step(m, browse.FilterDebouncedMsg{Seq: cur - 1, Query: "bucket-beta"})
	if got := m.browse.List.FilterQuery; got != "" {
		t.Fatalf("stale debounce applied filter %q", got)
	}
	if got := len(m.browse.List.Tbl.Rows()); got != len(sampleIDs) {
		t.Fatalf("rows after stale debounce = %d, want %d", got, len(sampleIDs))
	}

	m = step(m, browse.FilterDebouncedMsg{Seq: cur, Query: "bucket-beta"})
	if got := m.browse.List.FilterQuery; got != "bucket-beta" {
		t.Fatalf("latest debounce filter = %q, want bucket-beta", got)
	}
	if got := m.browse.List.Tbl.Rows(); len(got) != 1 || got[0][0] != "bucket-beta" {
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
	_ = m.openContextTable(contexts.TableCredentials)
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
	_ = m.openContextTable(contexts.TableCredentials)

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
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Mode = contexts.TableModeSSORegistrationModal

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

	m.width = 140 // wide enough for the 3-column action grid
	header := strings.Join(m.headerActions(), "\n")
	// The column-major grid is priority-ordered: context-specific service keys
	// (history/metrics/ssm for this EC2 list) lead, then mutations, then the
	// higher-priority generics. copy-id is the lowest priority and overflows
	// into the fullscreen ? help even at 3 columns, where it stays discoverable.
	for _, want := range []string{"history", "metrics", "ssm session", "create", "edit", "delete", "refresh", "columns"} {
		if !strings.Contains(header, want) {
			t.Fatalf("header actions missing %q:\n%s", want, header)
		}
	}
	for _, notWant := range []string{"command", "mark", "range", "clear marks", "copy id"} {
		if strings.Contains(header, notWant) {
			t.Fatalf("header actions exposed %q:\n%s", notWant, header)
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
	m := newTestModel(t)
	m.width = 160 // wide enough for a 2+ column action grid
	// 8 entries fill a 4-row, COLUMN-major grid: col0 = entries[0:4],
	// col1 = entries[4:8].
	rows := m.formatHeaderActions([]headerAction{
		{key: "r", desc: "refresh"},
		{key: "P", desc: "prefetch"},
		{key: "ctrl+x", desc: "extended"},
		{key: "S", desc: "save"},
		{key: "a", desc: "alpha"},
		{key: "b", desc: "beta"},
		{key: "c", desc: "gamma"},
		{key: "d", desc: "delta"},
	})
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4:\n%s", len(rows), strings.Join(rows, "\n"))
	}
	// The second column is left-aligned to a shared width, so its label starts
	// at the same offset on every row.
	first := strings.Index(rows[0], "<a>")
	second := strings.Index(rows[1], "<b>")
	if first < 0 || first != second {
		t.Fatalf("second column not left-aligned across rows: %q / %q", rows[0], rows[1])
	}
}

// TestProducePlusRoutesToRegistryBeforeCreate guards the dispatch ORDER: '+' is
// shared by Create (km.Create) and the SNS-publish service action (km.Produce),
// and handleBrowserKeys consults the registry BEFORE the generic Create entry.
// So on an SNS topic row '+' is claimed by the registry (publish reachable), and
// on a non-streamable type it is not (falls through to Create). Regression: '+'
// used to hit the Create case first, leaving SNS publish dead on the list.
func TestProducePlusRoutesToRegistryBeforeCreate(t *testing.T) {
	sns := browsingWithRows(t)
	sns.aws.typeName = "AWS::SNS::Topic" // svcsns.TargetTypeName
	if _, handled := sns.dispatchServiceAction(hotkey('+')); !handled {
		t.Error("'+' on an SNS topic was not claimed by the registry; publish unreachable")
	}

	other := browsingWithRows(t) // AWS::EC2::Instance — no list-level '+' action
	if _, handled := other.dispatchServiceAction(hotkey('+')); handled {
		t.Error("'+' on a non-streamable type was claimed by the registry; should fall to Create")
	}
}

func TestCommandAndContextTableBreadcrumbsAreIsolated(t *testing.T) {
	m := browsing(t)
	m.state = screenResourceType
	if got := m.shellBreadcrumbs(); strings.Contains(got, "command") {
		t.Fatalf("command screen breadcrumb = %q, should not include command", got)
	}

	m = browsing(t)
	_ = m.openContextTable(contexts.TableCredentials)
	got := m.shellBreadcrumbs()
	if !strings.Contains(got, "credentials") {
		t.Fatalf("context table breadcrumb = %q, want credentials", got)
	}
	if strings.Contains(got, "AWS::") {
		t.Fatalf("context table breadcrumb retained resource type: %q", got)
	}
}

// TestBreadcrumbOrderingInvariant guards the crumb ordering rule: a type-scoped
// operation overlay nests to the RIGHT of the active type (never the left), and
// a global screen overlay (help) replaces the whole stack.
func TestBreadcrumbOrderingInvariant(t *testing.T) {
	for _, tc := range []struct {
		name    string
		overlay overlayKind
		label   string
	}{
		{"metrics", overlayMetrics, "metrics"},
		{"session", overlaySession, "session"},
		{"tags", overlayTagEditor, "tags"},
		{"columns", overlayColumns, "columns"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := browsing(t)
			m.state = screenResourceList
			m.overlay = tc.overlay
			got := m.shellBreadcrumbs()
			typeIdx := strings.Index(got, m.aws.typeName)
			opIdx := strings.Index(got, tc.label)
			if typeIdx < 0 || opIdx < 0 {
				t.Fatalf("breadcrumbs %q missing type or %q crumb", got, tc.label)
			}
			if opIdx < typeIdx {
				t.Fatalf("operation crumb %q opened to the LEFT of the type: %q", tc.label, got)
			}
		})
	}

	// A global screen replaces the whole stack: just <help>, no resource type.
	m := browsing(t)
	m.state = screenResourceList
	m.overlay = overlayHelp
	got := m.shellBreadcrumbs()
	if !strings.Contains(got, "help") {
		t.Fatalf("help breadcrumb = %q, want help", got)
	}
	if strings.Contains(got, "AWS::") {
		t.Fatalf("global help screen retained the resource type: %q", got)
	}
}

// TestStaleDetailResultDropped: a browse.DetailReadyMsg from a superseded
// generation must be dropped — neither the open detail view nor the list row may
// change. This is the gen guard in Update's browse.DetailReadyMsg handler,
// exercised here through the detail screen (TestStaleGenerationDropped covers the
// list-row side; this asserts the open viewport is untouched).
func TestStaleDetailResultDropped(t *testing.T) {
	m := browsing(t)
	m.gen = 5
	m.state = screenResourceDetail
	m.browse.Detail.Reset("bucket-gamma") // identifier set, loaded=false, "loading…"
	before := m.browse.Detail.View(&m)

	// A successful result tagged with an OLD generation: had it not been dropped,
	// the !loaded detail view would have rendered the fresh JSON.
	m = drive(m, browse.DetailReadyMsg{
		Stamp:      browseStamp{Gen: m.gen - 1},
		Identifier: "bucket-gamma",
		JSON:       `{"Arn":"arn:aws:s3:::bucket-gamma"}`,
	})

	if m.browse.Detail.Loaded() {
		t.Error("stale detail result marked the detail view loaded")
	}
	if got := m.browse.Detail.View(&m); got != before {
		t.Errorf("stale detail result mutated the open detail view\nbefore:\n%s\nafter:\n%s", before, got)
	}
}

// TestStalePageResultDroppedViaUpdate: a browse.PageMsg from a superseded
// generation (same type/scope, older gen — the in-flight page-fill that 'r'
// refresh leaves running) must be dropped. The list screen's gen guard is already
// unit-tested directly (TestStalePageGenerationDropped_List); the distinct value
// here is that it survives top-level routing — Update dispatches browse.PageMsg
// to the screen handler even with no overlay, and the stale page is dropped end
// to end through drive(), not just when the screen.update is called by hand.
func TestStalePageResultDroppedViaUpdate(t *testing.T) {
	m := browsing(t)
	m.gen = 3
	m.browse.List.Reset()
	before := len(m.browse.List.IDs)

	stale := samplePageMsg(m)
	stale.Stamp.Gen = m.gen - 1 // superseded generation of the same type/scope

	m = drive(m, stale)

	if got := len(m.browse.List.IDs); got != before {
		t.Errorf("stale page appended rows: ids = %d, want %d", got, before)
	}
	if !m.browse.List.Loading {
		t.Error("stale page cleared the loading flag (it must be ignored entirely)")
	}
}

// TestCopyIdentifierFromListSetsStatus: pressing Y on the list screen with a
// selected row sets m.status to "copied <identifier>" and returns a non-nil
// tea.SetClipboard command (OSC 52). The clipboard write itself is a side
// effect handled by the runtime; we assert the status string here and confirm
// the method returns a non-nil Cmd when an identifier is available.
func TestCopyIdentifierFromListSetsStatus(t *testing.T) {
	m := drive(browsingWithRows(t), hotkey('Y'))

	want := "copied " + sampleIDs[0]
	if m.status != want {
		t.Errorf("status = %q, want %q", m.status, want)
	}
}

// TestCopyIdentifierFromDetailSetsStatus: Y on the detail screen copies the
// open resource's identifier (from detail.identifier, not the list cursor).
func TestCopyIdentifierFromDetailSetsStatus(t *testing.T) {
	m := browsingWithRows(t)
	m.state = screenResourceDetail
	m.browse.Detail.Reset(sampleIDs[2]) // "bucket-gamma"

	m = drive(m, hotkey('Y'))

	want := "copied " + sampleIDs[2]
	if m.status != want {
		t.Errorf("status = %q, want %q", m.status, want)
	}
}

// TestCopyIdentifierNoRowIsNoop: Y with no selected row (empty list) leaves
// m.status unchanged — copyActiveIdentifier is a no-op when there is no id.
func TestCopyIdentifierNoRowIsNoop(t *testing.T) {
	m := browsing(t) // no rows loaded, cursor at -1
	m.status = "prior"

	m = drive(m, hotkey('Y'))

	if m.status != "prior" {
		t.Errorf("status = %q, want prior (no-op)", m.status)
	}
}

// TestCopyIdentifierCmdIsNonNilWhenRowSelected: copyActiveIdentifier returns a
// non-nil Cmd (tea.SetClipboard) when an identifier is available. This is the
// clipboard seam — drive() discards it, so we call the method directly.
func TestCopyIdentifierCmdIsNonNilWhenRowSelected(t *testing.T) {
	m := browsingWithRows(t)

	cmd := m.copyActiveIdentifier()
	if cmd == nil {
		t.Error("copyActiveIdentifier returned nil, want tea.SetClipboard cmd")
	}
}
