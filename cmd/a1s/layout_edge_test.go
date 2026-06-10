package main

// Layout-extreme expect/property tests.
//
// Every other golden renders at the fixed 100x30 test terminal (see
// expect_test.go). These cover the degenerate sizes the measured-layout
// invariant has to survive — width 0 (the View() early-return sentinel), tiny
// heights where the resource-list status line must be dropped, and a live
// resize-reflow — all WITHIN the pure-state discipline: build the model, apply
// the size message synchronously via step()/drive() (no Cmds run, no message
// pump), render once, compare. The size message's Update handler is a pure state
// transition (it sets m.width/m.height and calls propagateSize), so step() is the
// correct, in-scope tool here.

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestLayoutWidthZeroSentinel: at width 0 the model can't know the frame width,
// so View() short-circuits to the "starting…" sentinel (shell_view.go) instead of
// laying out header/body/footer against an unknown width. newTestModel sizes to
// 100x30; a WindowSizeMsg{Width:0} drives it back to the pre-size state because
// the handler assigns m.width unconditionally. Both a substring assert (pins the
// exact early-return behaviour) and a golden (pins the whole frame) guard it.
func TestLayoutWidthZeroSentinel(t *testing.T) {
	m := newTestModel(t)
	m = step(m, tea.WindowSizeMsg{Width: 0, Height: 30})

	got := frame(m)
	if !strings.Contains(got, "starting…") {
		t.Errorf("width=0 frame should be the starting… sentinel, got:\n%q", got)
	}
	// The sentinel is the WHOLE frame: no header/body/footer chrome leaks through.
	if strings.Contains(got, "a1s") {
		t.Errorf("width=0 frame leaked header chrome, got:\n%q", got)
	}
	assertGolden(t, filepath.Join("layout", "width0"), got)
}

// tableFloor is the documented minimum height a bubbles table renders at: a
// header line plus its viewport (which collapses to empty at height 1). The
// resource-list body cannot go below this even when the model's bodyHeight()
// allotment is smaller — see setSize/statusVisible in screen_resourcelist.go and
// the measured-layout invariant this file protects.
const tableFloor = 2

// TestLayoutSmallHeightHonest is the small-terminal companion to
// TestListBodyHeightHonest (which covers h>=5). It targets the extreme heights
// 1..4 where the documented table-2-line floor collides with the header(1) +
// measured footer reservation, so the WHOLE frame can legitimately overflow the
// terminal. The genuine, controllable invariants at these sizes are about the
// part the screen owns:
//
//   - the resource-list BODY (table + reserved status line, i.e. view()) never
//     exceeds the body height the model allotted it (bodyHeight()) OR the
//     unavoidable table floor, whichever is larger — so the only overflow is the
//     documented floor, never the screen overshooting its allotment with an
//     unreserved status line; and
//   - statusVisible() tracks the BODY height, dropping the reserved status line
//     once the body is <=2 (the table floor) — gating view() to a table-only body
//     rather than table+status that would overflow the allotment.
//
// We also render a no-session pre-auth screen at each height purely to assert it
// does not panic at degenerate sizes (its form body has its own natural height
// that is not bounded by the terminal, so a frame-height assert would be wrong).
func TestLayoutSmallHeightHonest(t *testing.T) {
	for _, h := range []int{1, 2, 3, 4} {
		// Resource list: has data + a reserved pagination status line.
		ml := withSession(newTestModel(t))
		ml.state = screenResourceList
		ml.resourceList.reset()
		ml = step(ml, samplePageMsg(ml))
		ml = step(ml, tea.WindowSizeMsg{Width: termWidth, Height: h})

		// The screen body must fit its allotment (bodyHeight) once the table floor
		// is accounted for: any excess past the allotment is exactly the floor, never
		// the screen rendering an unreserved extra line on top of the table.
		bh := ml.bodyHeight()
		bodyCap := bh
		if bodyCap < tableFloor {
			bodyCap = tableFloor
		}
		body := ml.resourceList.view(&ml)
		if bl := lipgloss.Height(body); bl > bodyCap {
			t.Errorf("resourceList termHeight=%d: list body is %d lines, exceeds max(bodyHeight=%d, tableFloor=%d)=%d:\n%s",
				h, bl, bh, tableFloor, bodyCap, body)
		}

		// statusVisible() is gated on the BODY height (s.height, set by setSize from
		// bodyHeight), not the terminal height: status only when the body has room
		// past the table's 2-line floor.
		wantStatus := bh > tableFloor
		if ml.resourceList.statusVisible() != wantStatus {
			t.Errorf("resourceList termHeight=%d (bodyHeight=%d): statusVisible()=%v, want %v",
				h, bh, ml.resourceList.statusVisible(), wantStatus)
		}

		// A pre-auth screen (no session) must at least render without panicking at a
		// degenerate height.
		ms := newTestModel(t)
		ms = step(ms, tea.WindowSizeMsg{Width: termWidth, Height: h})
		if got := frame(ms); got == "" {
			t.Errorf("ssoConfig termHeight=%d: empty frame", h)
		}
	}
}

// TestReflowResizeRespectsHeights renders the resource list at the standard
// 100x30, then drives a shrink to 60x20 and renders again. Both frames must
// respect their own terminal height — the measured-layout invariant (footer
// reserved via lipgloss.Height, never pushed off-frame) survives a live resize,
// not just initial sizing. The reflowed 60x20 frame is goldened so a regression
// in narrow-terminal layout is reviewable as plain text. (Only height is
// asserted, not width: the ANSI-stripped frame carries lipgloss padding a few
// columns past the nominal width — the existing 100x30 goldens render ~104 wide
// — so the documented invariant here is height, mirroring TestListBodyHeightHonest.)
func TestReflowResizeRespectsHeights(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.resourceList.reset()
	m = step(m, samplePageMsg(m))

	// Initial 100x30 frame.
	big := frame(m)
	if lines := strings.Count(big, "\n") + 1; lines > termHeight {
		t.Errorf("100x30 frame is %d lines, exceeds %d:\n%s", lines, termHeight, big)
	}

	// Reflow to a smaller terminal.
	m = step(m, tea.WindowSizeMsg{Width: 60, Height: 20})
	small := frame(m)
	if lines := strings.Count(small, "\n") + 1; lines > 20 {
		t.Errorf("60x20 frame is %d lines, exceeds 20:\n%s", lines, small)
	}
	assertGolden(t, filepath.Join("layout", "reflow_60x20"), small)
}

// boundedBodyScenarios builds models parked in each screen/overlay state whose
// body is genuinely height-bounded (a bubbles table/viewport/list sized via
// setSize) — so a whole-frame height budget is a real invariant. The pre-auth
// SSO-config (huh form) and device-auth (fixed block) screens are excluded: their
// bodies have a natural height the terminal does not bound, so a frame-height
// assert there would be a FALSE invariant (see TestLayoutSmallHeightHonest).
func boundedBodyScenarios(t *testing.T) []struct {
	name  string
	build func() model
} {
	t.Helper()
	base := func() model {
		m := withSession(newTestModel(t))
		m.state = screenResourceList
		m.resourceList.reset()
		return step(m, samplePageMsg(m))
	}
	overlay := func(kind overlayKind, seed func(m *model)) func() model {
		return func() model {
			m := withSession(newTestModel(t))
			m.state = screenResourceList
			seed(&m)
			m.overlay = kind
			m.propagateSize()
			return m
		}
	}
	contextScreen := func(kind contextTableKind) func() model {
		return func() model {
			m := withSession(newTestModel(t))
			m.state = screenContextTable
			_ = m.contextTable.open(&m, kind)
			m.propagateSize()
			return m
		}
	}
	return []struct {
		name  string
		build func() model
	}{
		{"resourceList", base},
		{"resourceDetail", func() model {
			m := withSession(newTestModel(t))
			m.state = screenResourceDetail
			m.resourceDtl.show("res-alpha", strings.Repeat("Key: a value here\n", 200))
			m.propagateSize()
			return m
		}},
		{"typePaletteOverlay", overlay(overlayTypePalette, func(m *model) { m.resourceType.setItems(sampleTypes) })},
		{"contextCredentialsScreen", contextScreen(contextTableCredentials)},
		{"contextResourcesScreen", contextScreen(contextTableResources)},
	}
}

// TestScreenHeightBudgetHonest generalizes the resource-list height invariant
// (TestListBodyHeightHonest) to every bounded-body screen + overlay: at
// non-degenerate heights the WHOLE frame must fit the terminal height, so the
// footer is never pushed off the AltScreen frame. Two deliberate scopings keep
// this from codifying a FALSE invariant:
//
//   - HEIGHT-only. The ANSI-stripped frame carries lipgloss padding a few columns
//     past the nominal width (the 100x30 goldens render wider), so a width
//     assertion would be false by design.
//   - h>=12 only. The picker overlays render a full bubbles list — title + filter
//     prompt + pagination + status — whose minimum chrome is taller than the
//     resource table's documented 2-line floor, so below ~12 rows a picker body
//     legitimately overflows its allotment by a line (the same floor residual the
//     table has, one notch higher). Tiny heights (1..4) are covered per-screen by
//     TestLayoutSmallHeightHonest; this test asserts the cross-screen budget where
//     every bounded body genuinely fits.
func TestScreenHeightBudgetHonest(t *testing.T) {
	for _, sc := range boundedBodyScenarios(t) {
		for _, h := range []int{12, 16, 24, 30} {
			m := sc.build()
			m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: h})
			got := frame(m)
			if lines := strings.Count(got, "\n") + 1; lines > h {
				t.Errorf("%s @ termHeight=%d: frame is %d lines (overflows by %d):\n%s",
					sc.name, h, lines, lines-h, got)
			}
		}
	}
}

// TestScreenResizeIdempotent: resizing twice to the SAME size must render
// identically. A resize handler that accumulated state — re-deriving rows off the
// live cache, resetting scroll, or leaking a reserved line — would diverge on the
// second application. This guards the measured-layout path against such drift
// across every bounded-body screen + overlay.
func TestScreenResizeIdempotent(t *testing.T) {
	for _, sc := range boundedBodyScenarios(t) {
		for _, h := range []int{12, 24} {
			m := sc.build()
			m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: h})
			first := frame(m)
			m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: h})
			second := frame(m)
			if first != second {
				t.Errorf("%s @ termHeight=%d: re-applying the same size changed the frame:\nFIRST:\n%s\nSECOND:\n%s",
					sc.name, h, first, second)
			}
		}
	}
}

func TestFooterClearsTerminalLineSuffixes(t *testing.T) {
	m := withSession(newTestModel(t))
	_ = m.openContextTable(contextTableCredentials)
	m.propagateSize()

	footer := m.footerView()
	for _, line := range strings.Split(footer, "\n") {
		if !strings.HasSuffix(line, "\x1b[K") {
			t.Fatalf("footer line is missing clear-to-EOL sequence: %q", line)
		}
	}
}

func TestHeaderClearsTerminalLineSuffix(t *testing.T) {
	m := withSession(newTestModel(t))
	m.overlay = overlayColumns
	m.propagateSize()

	header := m.headerView()
	if !strings.HasSuffix(header, "\x1b[K") {
		t.Fatalf("header line is missing clear-to-EOL sequence: %q", header)
	}
}

func TestBodyClearsTerminalLineSuffixes(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
		make func(t *testing.T) model
	}{
		{
			name: "resource list table",
			line: "Identifier",
			make: func(t *testing.T) model {
				t.Helper()
				m := withSession(newTestModel(t))
				m.state = screenResourceList
				m.resourceList.reset()
				return step(m, samplePageMsg(m))
			},
		},
		{
			name: "column picker hint",
			line: "Marked rows",
			make: func(t *testing.T) model {
				t.Helper()
				m := withSession(newTestModel(t))
				m.state = screenResourceList
				_ = m.columnPicker.open([]string{"Arn", "State"}, []string{"Arn"})
				m.overlay = overlayColumns
				m.propagateSize()
				return m
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := tc.make(t).View().Content
			for _, line := range strings.Split(raw, "\n") {
				if strings.Contains(line, tc.line) {
					if !strings.HasSuffix(strings.TrimRight(line, " "), "\x1b[K") {
						t.Fatalf("body line containing %q is missing clear-to-EOL sequence: %q", tc.line, line)
					}
					return
				}
			}
			t.Fatalf("rendered frame did not contain body line %q:\n%s", tc.line, raw)
		})
	}
}

func TestFrameClearsTerminalLineSuffixesAfterRootJoin(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenResourceList
	m.resourceList.reset()
	m = step(m, samplePageMsg(m))
	_ = m.resourceType.showCommands(&m)
	m.overlay = overlayTypePalette
	m.propagateSize()

	raw := m.View().Content
	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		if !strings.HasSuffix(strings.TrimRight(line, " "), "\x1b[K") {
			t.Fatalf("frame line is missing final clear-to-EOL sequence: %q", line)
		}
	}

	footer := lines[len(lines)-1]
	if !strings.Contains(ansi.Strip(footer), "? help") {
		t.Fatalf("test did not render the command-palette footer, got: %q", footer)
	}
}

func TestColumnPickerHintFitsReservedLineAtNarrowWidth(t *testing.T) {
	m := openPicker(t,
		[]string{"AccountID", "Region", "Identifier", "Arn", "Tags"},
		[]string{"Arn", "Tags"},
	)
	m = step(m, tea.WindowSizeMsg{Width: 52, Height: 34})

	body := ansi.Strip(m.activeBody())
	for _, line := range strings.Split(body, "\n") {
		if !strings.Contains(line, "Marked rows") {
			continue
		}
		if w := lipgloss.Width(line); w > m.width {
			t.Fatalf("column picker hint width = %d, want <= %d: %q", w, m.width, line)
		}
		return
	}
	t.Fatalf("column picker body did not render the hint:\n%s", body)
}
