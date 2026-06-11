# Chart Component

Package: `internal/tui/chart`

`chart` is a render-only string wrapper over ntcharts v2's sparkline. It is a
pure function of `(label, values, size, style)`: no Bubble Tea model, no state,
no app effects. Given a fixed series it produces deterministic glyphs, so its
output is golden-testable.

## Responsibilities

- `Render(cell, w, h, styles)` draws one chart cell at exactly `w×h`: a label
  line plus a sparkline body of the cell's values (oldest-first).
- `Grid(cells, w, h, styles)` lays 1..4 cells out in a two-column grid filling
  `w×h` (the metrics pane's 2×2 shape; one column for a single cell).
- `Humanize(v)` formats a metric value compactly (`1.5k`, `2M`, `0.25`).

## Degrade contract

The cell never exceeds its requested width or height, and never corrupts the
frame at small sizes:

- unloaded → a dim `loading…` body;
- loaded but empty → a dim `no data` body;
- below the minimum legible canvas (`< 8` wide or `< 2` body lines) → the
  latest value (`→ 1.5k`) instead of a half-drawn sparkline;
- a label wider than the cell is clipped to width.

`Render` always emits exactly `h` lines so a `Grid` of cells stays aligned.

## Caller Responsibilities

Callers (the `internal/app/metrics` pane via `cmd/a1s`) own:

- fetching the metric series (CloudWatch GetMetricData) and windowing points
  into `[]float64`;
- the theme → `chart.Styles` mapping;
- the pane header, range/refresh keys, overlay routing, and help text.

The wrapper imports no app theme package: `chart.Styles` is plain lipgloss
styles supplied by the caller.

## Current Consumers

- `internal/app/metrics` — the metrics pane's 2×2 preset chart grid.
