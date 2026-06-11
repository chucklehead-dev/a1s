package shell

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestRenderKeepsRequestedHeightAndWidth(t *testing.T) {
	got := Render(FrameSpec{
		Width:  40,
		Height: 12,
		Header: HeaderSpec{
			Fields: []Field{
				{Label: "Context", Value: "prod"},
				{Label: "Credential", Value: "sdk"},
				{Label: "Account", Value: "111122223333"},
				{Label: "Region", Value: "us-east-1"},
			},
			Actions: []string{"<c> columns", "<r> refresh"},
		},
		Prompt:      "> res",
		BodyTitle:   "resources[2]",
		Body:        "row one\nrow two",
		Breadcrumbs: "<resources>",
		Footer:      "Use ':' for command mode.",
	})
	lines := strings.Split(got, "\n")
	if len(lines) != 12 {
		t.Fatalf("lines = %d, want 12:\n%s", len(lines), got)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != 40 {
			t.Fatalf("line %d width = %d, want 40: %q", i, got, line)
		}
	}
	if !strings.Contains(got, "> res") {
		t.Fatalf("prompt missing:\n%s", got)
	}
}

func TestHeaderKeepsLogoColumnStableWithSparseActions(t *testing.T) {
	lines := Header(HeaderSpec{
		Fields: []Field{
			{Label: "Scope", Value: "east"},
			{Label: "Credential", Value: "sdk"},
			{Label: "Account", Value: "111122223333"},
			{Label: "Region", Value: "us-east-1"},
		},
		Actions: []string{"<tab> complete"},
		Logo:    []string{"LOGO1", "LOGO2", "LOGO3"},
	}, 120)

	want := strings.Index(lines[0], "LOGO1")
	if want < 0 {
		t.Fatalf("first logo row missing: %#v", lines)
	}
	for i, logo := range []string{"LOGO2", "LOGO3"} {
		if got := strings.Index(lines[i+1], logo); got != want {
			t.Fatalf("logo row %d starts at %d, want %d:\n%q\n%q", i+2, got, want, lines[0], lines[i+1])
		}
	}
}

func TestBoxCompositesCenteredTitleOverNormalBorder(t *testing.T) {
	lines := Box("Pick", "row", 20, 3)
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3: %#v", len(lines), lines)
	}
	if got := lines[0]; got != "┌────── Pick ──────┐" {
		t.Fatalf("top border = %q", got)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != 20 {
			t.Fatalf("line %d width = %d, want 20: %q", i, got, line)
		}
	}
}

func TestBoxUsesPlainBorderWhenTitleDoesNotFit(t *testing.T) {
	lines := Box("title too long", "row", 8, 3)
	if got := lines[0]; got != "┌──────┐" {
		t.Fatalf("top border = %q", got)
	}
}

func TestPromptBoxHasNoTitleGap(t *testing.T) {
	lines := PromptBox("> res", 12)
	if got := lines[0]; got != "┌──────────┐" {
		t.Fatalf("prompt top border = %q", got)
	}
	if !strings.Contains(lines[1], "> res") {
		t.Fatalf("prompt body missing: %#v", lines)
	}
}

func TestBoxFitsWideRunes(t *testing.T) {
	lines := Box("入力", "東京", 12, 3)
	for i, line := range lines {
		if got := lipgloss.Width(line); got != 12 {
			t.Fatalf("line %d width = %d, want 12: %q", i, got, line)
		}
	}
	if !strings.Contains(lines[0], "入力") || !strings.Contains(lines[1], "東京") {
		t.Fatalf("wide text missing: %#v", lines)
	}
}

func TestFooterToastTruncatesWithEllipsis(t *testing.T) {
	// A status message wider than the terminal must end with "…", not be
	// silently clipped. Width 30 is narrower than the message below.
	longToast := "operation failed: could not start the session because AccessDeniedException"
	lines := Footer("", longToast, "help", 30)
	if len(lines) != 2 {
		t.Fatalf("footer lines = %d, want 2", len(lines))
	}
	if !strings.HasSuffix(strings.TrimRight(lines[0], " "), "…") {
		t.Fatalf("truncated toast does not end with ellipsis: %q", lines[0])
	}
	if got := lipgloss.Width(lines[0]); got != 30 {
		t.Fatalf("line width = %d, want 30: %q", got, lines[0])
	}
}

func TestFooterToastUsesBreadcrumbRow(t *testing.T) {
	lines := Footer("<resources>", "loading page 2", "help", 40)
	if len(lines) != 2 {
		t.Fatalf("footer lines = %d, want 2", len(lines))
	}
	if !strings.Contains(lines[0], "loading page 2") {
		t.Fatalf("toast missing from breadcrumb row: %q", lines[0])
	}
	if strings.Contains(lines[0], "<resources>") {
		t.Fatalf("toast should obscure breadcrumbs in this plain renderer: %q", lines[0])
	}
}

func TestFooterRightAlignsActivityWithBreadcrumbs(t *testing.T) {
	lines := Footer("<resources>", "", "help", 40, "fetching 1/3")
	if len(lines) != 2 {
		t.Fatalf("footer lines = %d, want 2", len(lines))
	}
	if !strings.Contains(lines[0], "<resources>") {
		t.Fatalf("breadcrumbs missing: %q", lines[0])
	}
	if !strings.HasSuffix(lines[0], "fetching 1/3") {
		t.Fatalf("activity not right-aligned: %q", lines[0])
	}
	if got := lipgloss.Width(lines[0]); got != 40 {
		t.Fatalf("line width = %d, want 40: %q", got, lines[0])
	}
}
