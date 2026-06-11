package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svcecs "github.com/chucklehead-dev/a1s/internal/app/svc/ecs"
)

// *model implements svcecs.Host: the ECS exec cluster's facade onto the root
// model. Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ svcecs.Host = (*model)(nil)

// SetStatus and SetBusy are shared with other host facades (same signatures,
// same model methods).

func (m *model) CloseECSOverlay() { m.closeOverlay() }

func (m *model) ShowECSError(title string, target svcecs.Target, err error) {
	fields := []errorModalField{
		{Label: "operation", Value: "ExecuteCommand"},
		{Label: "service", Value: target.ServiceName},
		{Label: "cluster", Value: target.Cluster},
	}
	if target.Region != "" {
		fields = append(fields, errorModalField{Label: "region", Value: target.Region})
	}
	if target.RoleLabel != "" {
		fields = append(fields, errorModalField{Label: "identity", Value: target.RoleLabel})
	}
	m.showErrorModal(title, err, fields...)
}

// ecsExecModalAdapter binds the carved ECS exec modal (which takes
// svcecs.Host) onto the registry's screenController contract, constructed
// per-lookup from the passed model.
type ecsExecModalAdapter struct{ m *model }

var _ screenController = ecsExecModalAdapter{}

func (a ecsExecModalAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.ecsExec.UpdateModal(m, msg)
}

func (a ecsExecModalAdapter) view(m *model) string { return m.ecsExec.ModalView() }

func (a ecsExecModalAdapter) setSize(w, h int) { a.m.ecsExec.Modal.SetSize(w, h) }

func (a ecsExecModalAdapter) helpBindings(m *model) []key.Binding {
	return m.ecsExec.ModalHelpBindings()
}
