package sessions

import tea "charm.land/bubbletea/v2"

// Host is the sessions cluster's facade onto the app, implemented by *model
// in cmd/a1s (sessions_host.go, compile-asserted). Deliberately tiny — three
// methods, mirroring streams.Host: the modal resolves its SSM client at open
// time app-side (through the row's origin scope), async results are
// stale-guarded inside the package by the modal generation, and
// cross-cluster reads ride exported Component methods (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseSessionOverlay closes the session overlay (app-level enum flip).
	CloseSessionOverlay()
}
