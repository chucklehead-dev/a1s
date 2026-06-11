package sfn

import tea "charm.land/bubbletea/v2"

// Host is the sfn cluster's facade onto the app, implemented by *model in
// cmd/a1s (sfn_host.go, compile-asserted). Deliberately tiny — three methods
// mirroring kinesis.Host. Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// ShowSFNError routes a terminal operation failure to the app's
	// full-width error modal.
	ShowSFNError(title, detail string)
}
