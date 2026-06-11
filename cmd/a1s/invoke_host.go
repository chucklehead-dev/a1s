package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/invoke"
)

// *model implements invoke.Host: the invoke cluster's facade onto the root
// model. Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ invoke.Host = (*model)(nil)

// SetStatus and SetBusy are shared with browse.Host (same signatures, same
// model methods).

func (m *model) CloseInvokeOverlay() { m.closeOverlay() }

// invokeModalAdapter binds the carved invoke modal (which takes invoke.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type invokeModalAdapter struct{ m *model }

var _ screenController = invokeModalAdapter{}

func (a invokeModalAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.lambdaInvoke.UpdateModal(m, msg)
}

func (a invokeModalAdapter) view(m *model) string { return m.lambdaInvoke.ModalView() }

func (a invokeModalAdapter) setSize(w, h int) { a.m.lambdaInvoke.Modal.SetSize(w, h) }

func (a invokeModalAdapter) helpBindings(m *model) []key.Binding {
	return m.lambdaInvoke.ModalHelpBindings()
}
