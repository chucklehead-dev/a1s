package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/svc/secrets"
)

// *model implements secrets.Host: the Secrets Manager cluster's facade onto
// the root model. Every method is a one-line delegation to an existing model
// method — growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ secrets.Host = (*model)(nil)

// SetStatus and SetBusy are shared with other host facades (same signatures,
// same model methods).

func (m *model) CloseSecretsOverlay() { m.closeOverlay() }

func (m *model) ShowSecretsError(title, detail string) {
	m.showErrorModal(title, &secretsStringError{title: title, detail: detail})
}

// secretsStringError adapts a bare string pair to the error interface for
// showErrorModal (which expects an error value for %v formatting).
type secretsStringError struct {
	title  string
	detail string
}

func (e *secretsStringError) Error() string {
	if e.detail != "" {
		return e.detail
	}
	return e.title
}

// secretsRevealModalAdapter binds the secrets reveal modal (which takes
// secrets.Host) onto the registry's screenController contract, constructed
// per-lookup from the passed model.
type secretsRevealModalAdapter struct{ m *model }

var _ screenController = secretsRevealModalAdapter{}

func (a secretsRevealModalAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.secretsReveal.UpdateReveal(m, msg)
}

func (a secretsRevealModalAdapter) view(m *model) string {
	return m.secretsReveal.RevealView()
}

func (a secretsRevealModalAdapter) setSize(w, h int) {
	a.m.secretsReveal.Reveal.SetSize(w, h)
}

func (a secretsRevealModalAdapter) helpBindings(_ *model) []key.Binding {
	// The reveal surface uses plain strings for help, not key.Binding.
	// Return nil; the status line carries the context.
	return nil
}
