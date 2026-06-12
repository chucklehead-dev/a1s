package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svceks "github.com/chucklehead-dev/a1s/internal/app/svc/eks"
)

// *model implements svceks.Host: the EKS handoff cluster's facade onto the
// root model. Every method is a one-line delegation to an existing model
// method — growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ svceks.Host = (*model)(nil)

// SetStatus and SetBusy are shared with other host facades (same signatures,
// same model methods).

func (m *model) CloseEKSOverlay() { m.closeOverlay() }

func (m *model) ShowEKSError(title string, target svceks.Target, err error) {
	fields := []errorModalField{
		{Label: "operation", Value: "DescribeCluster"},
		{Label: "cluster", Value: target.ClusterName},
	}
	if target.Region != "" {
		fields = append(fields, errorModalField{Label: "region", Value: target.Region})
	}
	if target.RoleLabel != "" {
		fields = append(fields, errorModalField{Label: "identity", Value: target.RoleLabel})
	}
	m.showErrorModal(title, err, fields...)
}

// eksModalAdapter binds the carved EKS handoff modal (which takes svceks.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type eksModalAdapter struct{ m *model }

var _ screenController = eksModalAdapter{}

func (a eksModalAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.eksHandoff.UpdateModal(m, msg)
}

func (a eksModalAdapter) view(m *model) string { return m.eksHandoff.ModalView() }

func (a eksModalAdapter) setSize(w, h int) { a.m.eksHandoff.Modal.SetSize(w, h) }

func (a eksModalAdapter) helpBindings(m *model) []key.Binding {
	return m.eksHandoff.ModalHelpBindings()
}
