package main

// Secrets Manager reveal entry point: the 'enter' hotkey on
// AWS::SecretsManager::Secret rows. The Secrets Manager client resolves
// through the row's origin scope; the confirm gate, fetch, and value
// display live in internal/app/svc/secrets.

import (
	tea "charm.land/bubbletea/v2"

	svcsecrets "github.com/chucklehead-dev/a1s/internal/app/svc/secrets"
)

// secretsRevealAvailable reports whether the selected list row can open the
// Secrets Manager reveal overlay: browsing AWS::SecretsManager::Secret with
// a row selected.
func (m *model) secretsRevealAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svcsecrets.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openSecretsReveal opens the Secrets Manager reveal overlay for the selected
// secret row. The fetcher resolves through the row's origin scope; the confirm
// gate, fetch, and value display are managed by the secrets cluster.
func (m *model) openSecretsReveal() tea.Cmd {
	if !m.secretsRevealAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if m.aws == nil {
		return nil
	}

	// Secret identifier: the CloudControl identifier for AWS::SecretsManager::Secret.
	secretID := ref.Identifier

	fetcher, err := m.secretsValueFetcherForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open secret reveal", err,
			m.resourceErrorFields("secretsmanager:GetSecretValue", svcsecrets.TargetTypeName, ref.Scope)...)
		return nil
	}

	// Bind the fetcher into the component session for this reveal lifetime.
	m.secretsReveal.Session.Fetcher = fetcher

	open := m.secretsReveal.OpenReveal(m, secretID)
	m.setOverlay(overlaySecretsReveal)
	return open
}
