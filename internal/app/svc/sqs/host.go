package sqs

import tea "charm.land/bubbletea/v2"

// Host is the sqs cluster's facade onto the app, implemented by *model in
// cmd/a1s (sqs_host.go, compile-asserted). Deliberately tiny — mirroring
// sessions.Host: the poll surface resolves its SQS clients at open time
// app-side (through the row's origin scope), async results are stale-guarded
// inside the package by the poll generation, and cross-cluster reads ride
// exported Component methods (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseSQSOverlay closes the SQS poll overlay (app-level enum flip).
	CloseSQSOverlay()
	// ShowSQSError routes a terminal operation failure to the app's
	// full-width error modal (which wraps long messages). Use for failures
	// where the full formatted error must be readable.
	ShowSQSError(title, detail string)
	// ReadOnly reports whether the app is in --read-only mode. The poll form
	// stays available so messages can be inspected; the consume/produce/redrive
	// mutations are gated on it.
	ReadOnly() bool
}
