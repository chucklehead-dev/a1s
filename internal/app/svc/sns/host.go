package sns

import tea "charm.land/bubbletea/v2"

// Host is the sns cluster's facade onto the app, implemented by *model in
// cmd/a1s (sns_host.go, compile-asserted). Deliberately tiny — four methods,
// mirroring sqs.Host and invoke.Host: the publish surface resolves its SNS
// clients at open time app-side (through the row's origin scope), async
// results are stale-guarded inside the package by the publish generation, and
// cross-cluster reads ride exported Component methods (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseSNSOverlay closes the SNS publish overlay (app-level enum flip).
	CloseSNSOverlay()
	// ShowSNSError routes a terminal operation failure to the app's
	// full-width error modal (which wraps long messages). Use for failures
	// where the full formatted error must be readable.
	ShowSNSError(title, detail string)
}
