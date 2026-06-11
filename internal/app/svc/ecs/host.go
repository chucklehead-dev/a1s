package ecs

import tea "charm.land/bubbletea/v2"

// Host is the ecs cluster's facade onto the app, implemented by *model in
// cmd/a1s (ecs_host.go, compile-asserted). Deliberately tiny — four methods,
// mirroring sessions.Host: the modal resolves its ECS client at open time
// app-side (through the row's origin scope), async results are stale-guarded
// inside the package by the modal generation, and cross-cluster reads ride
// exported Component methods (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseECSOverlay closes the ECS exec overlay (app-level enum flip).
	CloseECSOverlay()
	// ShowECSError routes a terminal operation failure to the app's
	// full-width error modal (which wraps long messages).
	ShowECSError(title string, target Target, err error)
}
