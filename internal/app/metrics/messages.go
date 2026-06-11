package metrics

// Async result message for the metrics pane. It carries the pane generation;
// the handler drops mismatches (the stale-guard recipe in docs/ARCHITECTURE.md
// — the pane's discriminator is its own Gen, bumped on every open/refresh/
// range-change/close, because the pane outlives no browse transitions:
// closing it always bumps).

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// SeriesMsg delivers the one batched GetMetricData result for the pane. The
// whole pane load is exactly one call, so there is no cursor/chaining — one
// message completes the load (success or error).
type SeriesMsg struct {
	Gen    int
	Series []awsclient.MetricSeries
	Err    error
}
