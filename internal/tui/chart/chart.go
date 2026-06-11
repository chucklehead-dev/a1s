// Package chart is a thin, app-effect-free string renderer for metric series,
// wrapping ntcharts v2's sparkline as RENDER-ONLY: it owns no Bubble Tea model,
// starts no work, and is a pure function of (label, values, size, style). The
// output is deterministic given a fixed series, so it is golden-testable.
// Contract: docs/components/chart.md.
package chart

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/NimbleMarkets/ntcharts/v2/sparkline"
)

// minChartWidth / minChartHeight are the smallest cell the sparkline body is
// drawn in. Below them the cell degrades to a label + summary line so a narrow
// pane never corrupts the frame (the sparkline canvas needs room to draw).
const (
	minChartWidth  = 8
	minChartHeight = 2
)

// Cell is one chart's render inputs: a human label, the windowed values
// (oldest-first), and whether a load has completed. Loaded with no values
// renders an explicit "no data" body rather than an empty canvas.
type Cell struct {
	Label  string
	Values []float64
	Loaded bool
}

// Styles carry the palette the cell renders with. All fields are plain
// lipgloss styles so the wrapper imports no app theme package.
type Styles struct {
	Label   lipgloss.Style
	Spark   lipgloss.Style
	Dim     lipgloss.Style
	Current lipgloss.Style
}

// Render draws one cell at exactly w×h, label line included. The body is a
// sparkline of the values; degraded cells (too narrow/short, unloaded, or
// empty) render a deterministic text body instead. Render never returns more
// than h lines or wider than w columns.
func Render(c Cell, w, h int, st Styles) string {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	label := clip(c.Label, w)
	header := st.Label.Render(label)
	bodyH := h - 1
	if bodyH < 1 {
		// No room for a body: the label alone fills the cell.
		return lipgloss.NewStyle().MaxWidth(w).Render(header)
	}

	body := renderBody(c, w, bodyH, st)
	return lipgloss.JoinVertical(lipgloss.Left, header, body)
}

// Grid lays cells out in a 2-column grid filling w×h. Cells are placed
// row-major (top-left, top-right, bottom-left, bottom-right); a 2×2 grid is
// the metrics pane's shape, but Grid handles 1..4 cells so a type with fewer
// presets still fills the space. The cell size is computed from w/h so the
// composed block never exceeds w columns or h lines.
func Grid(cells []Cell, w, h int, st Styles) string {
	if len(cells) == 0 {
		return padBody(st.Dim.Render("no metrics"), w, h)
	}
	cols := 2
	if len(cells) == 1 {
		cols = 1
	}
	rows := (len(cells) + cols - 1) / cols
	// One column gap between the two columns when present.
	gap := 0
	if cols == 2 {
		gap = 1
	}
	cellW := (w - gap) / cols
	if cellW < 1 {
		cellW = 1
	}
	cellH := h / rows
	if cellH < 1 {
		cellH = 1
	}

	var rowBlocks []string
	for r := 0; r < rows; r++ {
		var rowCells []string
		for cIdx := 0; cIdx < cols; cIdx++ {
			i := r*cols + cIdx
			if i >= len(cells) {
				rowCells = append(rowCells, padBody("", cellW, cellH))
				continue
			}
			rowCells = append(rowCells, Render(cells[i], cellW, cellH, st))
		}
		if cols == 2 {
			rowBlocks = append(rowBlocks, lipgloss.JoinHorizontal(lipgloss.Top, rowCells[0], strings.Repeat(" ", gap), rowCells[1]))
		} else {
			rowBlocks = append(rowBlocks, rowCells[0])
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, rowBlocks...)
}

// renderBody draws the sparkline (or a degraded text body) at w×bodyH.
func renderBody(c Cell, w, bodyH int, st Styles) string {
	switch {
	case !c.Loaded:
		return padBody(st.Dim.Render("loading…"), w, bodyH)
	case len(c.Values) == 0:
		return padBody(st.Dim.Render("no data"), w, bodyH)
	case w < minChartWidth || bodyH < minChartHeight:
		// Too small for a legible canvas: show the latest value instead of a
		// corrupted half-cell sparkline (the documented narrow-width degrade).
		return padBody(st.Current.Render(latestLabel(c.Values)), w, bodyH)
	}

	sl := sparkline.New(w, bodyH)
	sl.Style = st.Spark
	sl.PushAll(c.Values)
	sl.Draw()
	spark := sl.View()
	// The latest value reads under the spark when there is a spare line.
	if bodyH >= 3 {
		spark = lipgloss.JoinVertical(lipgloss.Left,
			sparkLines(spark, bodyH-1),
			st.Dim.Render(clip(latestLabel(c.Values), w)))
	}
	return padBody(spark, w, bodyH)
}

// sparkLines clamps a multi-line spark render to at most n lines (top-aligned).
func sparkLines(s string, n int) string {
	if n < 1 {
		n = 1
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

// latestLabel formats the most recent value compactly (e.g. "1.2k", "503").
func latestLabel(values []float64) string {
	if len(values) == 0 {
		return ""
	}
	return "→ " + Humanize(values[len(values)-1])
}

// Humanize formats a metric value compactly: integers print whole, large
// magnitudes get k/M/G suffixes, small fractions keep two decimals.
func Humanize(v float64) string {
	neg := v < 0
	a := v
	if neg {
		a = -a
	}
	var s string
	switch {
	case a >= 1e9:
		s = trim(a/1e9) + "G"
	case a >= 1e6:
		s = trim(a/1e6) + "M"
	case a >= 1e3:
		s = trim(a/1e3) + "k"
	case a == float64(int64(a)):
		s = fmt.Sprintf("%d", int64(a))
	default:
		s = fmt.Sprintf("%.2f", a)
	}
	if neg {
		return "-" + s
	}
	return s
}

func trim(v float64) string {
	s := fmt.Sprintf("%.1f", v)
	return strings.TrimSuffix(s, ".0")
}

// padBody clamps content to w columns and pads/truncates it to exactly h
// lines, so a cell always occupies its full allotment (grid stays aligned).
func padBody(content string, w, h int) string {
	clamped := lipgloss.NewStyle().MaxWidth(w).Render(content)
	lines := strings.Split(clamped, "\n")
	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

// clip truncates s to at most w display columns.
func clip(s string, w int) string {
	if w < 1 {
		return ""
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(s)
}
