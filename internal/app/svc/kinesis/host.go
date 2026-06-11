package kinesis

import tea "charm.land/bubbletea/v2"

// Host is the kinesis cluster's facade onto the app, implemented by *model
// in cmd/a1s (kinesis_host.go, compile-asserted). Deliberately tiny — three
// methods mirroring streams.Host, sessions.Host, and invoke.Host.
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseKinesisOverlay closes the shard table overlay (app-level enum flip).
	CloseKinesisOverlay()
}
