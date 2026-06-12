package eks

import tea "charm.land/bubbletea/v2"

// Host is the eks cluster's facade onto the app, implemented by *model in
// cmd/a1s (eks_host.go, compile-asserted). Deliberately tiny — four methods,
// mirroring sessions.Host/ecs.Host: the modal resolves its EKS describer at
// open time app-side (through the row's origin scope), async results are
// stale-guarded inside the package by the modal generation, and cross-cluster
// reads ride exported Component methods (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseEKSOverlay closes the EKS handoff overlay (app-level enum flip).
	CloseEKSOverlay()
	// ShowEKSError routes a DescribeCluster failure to the app's full-width
	// error modal (which wraps long messages).
	ShowEKSError(title string, target Target, err error)
}
