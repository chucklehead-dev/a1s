package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/sessions"
)

// *model implements sessions.Host: the sessions cluster's facade onto the
// root model. Every method is a one-line delegation to an existing model
// method — growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ sessions.Host = (*model)(nil)

// SetStatus and SetBusy are shared with browse.Host (same signatures, same
// model methods).

func (m *model) CloseSessionOverlay() { m.closeOverlay() }

func (m *model) ShowSessionError(title string, target sessions.Target, err error) {
	fields := []errorModalField{
		{Label: "operation", Value: "StartSession"},
		{Label: "instance", Value: target.InstanceID},
	}
	if target.Region != "" {
		fields = append(fields, errorModalField{Label: "region", Value: target.Region})
	}
	if target.RoleLabel != "" {
		fields = append(fields, errorModalField{Label: "identity", Value: target.RoleLabel})
	}
	m.showErrorModal(title, err, fields...)
}

// sessionModalAdapter binds the carved session modal (which takes
// sessions.Host) onto the registry's screenController contract, constructed
// per-lookup from the passed model.
type sessionModalAdapter struct{ m *model }

var _ screenController = sessionModalAdapter{}

func (a sessionModalAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.sessions.UpdateModal(m, msg)
}
func (a sessionModalAdapter) view(m *model) string { return m.sessions.ModalView() }
func (a sessionModalAdapter) setSize(w, h int)     { a.m.sessions.Modal.SetSize(w, h) }
func (a sessionModalAdapter) helpBindings(m *model) []key.Binding {
	return m.sessions.ModalHelpBindings()
}
