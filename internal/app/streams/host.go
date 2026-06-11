package streams

import tea "charm.land/bubbletea/v2"

// Host is the streams cluster's facade onto the app, implemented by *model
// in cmd/a1s (streams_host.go, compile-asserted). Deliberately tiny — three
// methods: the pane resolves its sources at open time app-side, async
// results are stale-guarded inside the package by pane generation, and
// cross-cluster reads ride exported Component methods (the free direction),
// so the facade carries only the app effects the pane cannot own. Growth
// beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseStreamOverlay closes the event-stream overlay (app-level enum flip).
	CloseStreamOverlay()
}
