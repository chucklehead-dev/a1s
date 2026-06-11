package modal

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

// TestTitleAndBodyTrimsPaddedTitle: lipgloss.JoinVertical pads every line to
// the widest one, so a view's title line arrives space-padded; the split
// must trim it or Box drops a title wider than the frame.
func TestTitleAndBodyTrimsPaddedTitle(t *testing.T) {
	raw := lipgloss.JoinVertical(lipgloss.Left,
		"Columns",
		"",
		strings.Repeat("x", 60),
	)
	title, body := TitleAndBody(raw)
	if title != "Columns" {
		t.Fatalf("title = %q, want %q (trailing pad trimmed)", title, "Columns")
	}
	if !strings.Contains(body, "xxx") {
		t.Fatalf("body lost content: %q", body)
	}
	boxed := Boxed(raw, 70, 10, "")
	if !strings.Contains(strings.Split(boxed, "\n")[0], "Columns") {
		t.Fatalf("Boxed dropped the padded title:\n%s", boxed)
	}
}

func TestRenderBuildsBorderedModal(t *testing.T) {
	got := Render(Spec{Title: "Confirm", Body: "Delete row?", Width: 24, Height: 5})
	lines := strings.Split(got, "\n")
	if len(lines) != 5 {
		t.Fatalf("lines = %d, want 5:\n%s", len(lines), got)
	}
	if !strings.Contains(lines[0], "Confirm") {
		t.Fatalf("title missing: %q", lines[0])
	}
	if !strings.Contains(got, "Delete row?") {
		t.Fatalf("body missing:\n%s", got)
	}
	for i, line := range strings.Split(got, "\n") {
		if got := lipgloss.Width(line); got != 24 {
			t.Fatalf("line %d width = %d, want 24: %q", i, got, line)
		}
	}
}
