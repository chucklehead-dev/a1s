package secrets

import tea "charm.land/bubbletea/v2"

// Host is the secrets cluster's facade onto the app, implemented by *model
// in cmd/a1s (secrets_host.go, compile-asserted). Deliberately tiny —
// four methods, mirroring the sqs.Host shape: the reveal surface resolves
// its Secrets Manager client at open time app-side (through the row's
// origin scope), async results are stale-guarded inside the package by the
// reveal generation, and cross-cluster reads ride exported Component methods
// (the free direction).
// Growth beyond one-line delegations is facade leak.
type Host interface {
	// SetStatus sets the footer status line.
	SetStatus(status string)
	// SetBusy arms or clears the global spinner; when arming it returns the
	// spinner tick command to batch (nil otherwise).
	SetBusy(busy bool) tea.Cmd
	// CloseSecretsOverlay closes the secrets reveal overlay (app-level enum flip).
	CloseSecretsOverlay()
	// ShowSecretsError routes a terminal operation failure to the app's
	// full-width error modal (which wraps long messages).
	ShowSecretsError(title, detail string)
}
