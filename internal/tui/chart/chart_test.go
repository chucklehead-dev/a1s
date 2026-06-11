package chart

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

// plainStyles renders without color so golden glyph comparisons are stable
// regardless of the terminal's color profile.
func plainStyles() Styles {
	s := lipgloss.NewStyle()
	return Styles{Label: s, Spark: s, Dim: s, Current: s}
}

// stripTrailing trims trailing spaces per line so width-padding (which lipgloss
// may or may not emit) doesn't make goldens brittle; the glyph content is what
// matters.
func stripTrailing(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

func TestRenderSparklineGolden(t *testing.T) {
	c := Cell{Label: "Invocations", Values: []float64{1, 2, 3, 4, 5, 6, 7, 8}, Loaded: true}
	got := stripTrailing(Render(c, 12, 5, plainStyles()))
	want := strings.Join([]string{
		"Invocations",
		"          ▄█",
		"        ▄███",
		"      ▄█████",
		"→ 8",
	}, "\n")
	if got != want {
		t.Errorf("render mismatch:\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderHeightContract(t *testing.T) {
	// Render must occupy exactly h lines for any h>=1 so the grid stays aligned.
	c := Cell{Label: "Errors", Values: []float64{3, 1, 4, 1, 5}, Loaded: true}
	for h := 1; h <= 6; h++ {
		got := Render(c, 14, h, plainStyles())
		if n := strings.Count(got, "\n") + 1; n != h {
			t.Errorf("h=%d produced %d lines:\n%s", h, n, got)
		}
	}
}

func TestRenderUnloaded(t *testing.T) {
	got := stripTrailing(Render(Cell{Label: "Pending"}, 12, 3, plainStyles()))
	if !strings.Contains(got, "loading…") {
		t.Errorf("unloaded cell should show loading, got:\n%s", got)
	}
}

func TestRenderEmptyLoaded(t *testing.T) {
	got := stripTrailing(Render(Cell{Label: "Quiet", Loaded: true}, 12, 3, plainStyles()))
	if !strings.Contains(got, "no data") {
		t.Errorf("empty loaded cell should show no data, got:\n%s", got)
	}
}

func TestRenderNarrowDegrades(t *testing.T) {
	// Below the minimum chart size the cell must show the latest value, not a
	// corrupted canvas — and must not exceed the requested width.
	got := Render(Cell{Label: "X", Values: []float64{500, 600, 700}, Loaded: true}, 6, 3, plainStyles())
	if !strings.Contains(got, "700") {
		t.Errorf("narrow cell should show latest value, got:\n%s", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if lipgloss.Width(line) > 6 {
			t.Errorf("narrow cell line exceeds width 6: %q (%d)", line, lipgloss.Width(line))
		}
	}
}

func TestRenderNeverExceedsWidth(t *testing.T) {
	c := Cell{Label: "A very long metric label that should be clipped", Values: []float64{1, 2, 3}, Loaded: true}
	got := Render(c, 10, 4, plainStyles())
	for _, line := range strings.Split(got, "\n") {
		if w := lipgloss.Width(line); w > 10 {
			t.Errorf("line %q width %d exceeds 10", line, w)
		}
	}
}

func TestGridFourCells(t *testing.T) {
	cells := []Cell{
		{Label: "A", Values: []float64{1, 2, 3}, Loaded: true},
		{Label: "B", Values: []float64{3, 2, 1}, Loaded: true},
		{Label: "C", Values: []float64{1, 1, 1}, Loaded: true},
		{Label: "D", Loaded: true},
	}
	got := Grid(cells, 24, 8, plainStyles())
	if w := lipgloss.Width(got); w > 24 {
		t.Errorf("grid width %d exceeds 24", w)
	}
	if n := strings.Count(got, "\n") + 1; n > 8 {
		t.Errorf("grid height %d exceeds 8", n)
	}
	// All four labels appear (two rows, two columns).
	for _, label := range []string{"A", "B", "C", "D"} {
		if !strings.Contains(got, label) {
			t.Errorf("grid missing cell label %q:\n%s", label, got)
		}
	}
}

func TestGridEmpty(t *testing.T) {
	got := stripTrailing(Grid(nil, 20, 4, plainStyles()))
	if !strings.Contains(got, "no metrics") {
		t.Errorf("empty grid should note no metrics, got:\n%s", got)
	}
}

func TestHumanize(t *testing.T) {
	tests := map[float64]string{
		0:          "0",
		42:         "42",
		1500:       "1.5k",
		2000:       "2k",
		1500000:    "1.5M",
		2000000:    "2M",
		3000000000: "3G",
		0.25:       "0.25",
		-503:       "-503",
	}
	for in, want := range tests {
		if got := Humanize(in); got != want {
			t.Errorf("Humanize(%v) = %q, want %q", in, got, want)
		}
	}
}
