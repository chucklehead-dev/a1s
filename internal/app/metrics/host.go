package metrics

import tea "charm.land/bubbletea/v2"

// Host is the metrics cluster's facade onto the app, implemented by *model in
// cmd/a1s (metrics_host.go, compile-asserted). Deliberately tiny — three
// methods, the same shape as streams.Host and sessions.Host: the pane
// resolves its getter at open time app-side, async results are stale-guarded
// inside the package by pane generation, and cross-cluster reads ride
// exported Component methods (the free direction). Growth beyond one-line
// delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseMetricsOverlay closes the metrics overlay (app-level enum flip).
	CloseMetricsOverlay()
}
