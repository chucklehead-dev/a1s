package invoke

import tea "charm.land/bubbletea/v2"

// Host is the invoke cluster's facade onto the app, implemented by *model in
// cmd/a1s (invoke_host.go, compile-asserted). Deliberately tiny — three
// methods, mirroring streams.Host and sessions.Host: the invoker resolves
// app-side at open time through the row's origin scope, async results are
// stale-guarded inside the package by the modal generation, and cross-cluster
// reads ride exported Component methods (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseInvokeOverlay closes the invoke overlay (app-level enum flip).
	CloseInvokeOverlay()
}
