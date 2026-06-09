package modal

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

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
