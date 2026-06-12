package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
)

// *model implements sqs.Host: the SQS cluster's facade onto the root model.
// Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ sqs.Host = (*model)(nil)

// SetStatus and SetBusy are shared with other host facades (same signatures,
// same model methods).

func (m *model) CloseSQSOverlay() { m.closeOverlay() }

// ReadOnly reports --read-only mode, gating the SQS modal's consume/produce/
// redrive mutations (sqs.Host); the poll form itself stays available.
func (m *model) ReadOnly() bool { return m.readOnly }

func (m *model) ShowSQSError(title, detail string) {
	m.showErrorModal(title, &sqsStringError{title: title, detail: detail})
}

// sqsStringError adapts a bare string pair to the error interface for
// showErrorModal (which expects an error value for %v formatting).
type sqsStringError struct {
	title  string
	detail string
}

func (e *sqsStringError) Error() string {
	if e.detail != "" {
		return e.detail
	}
	return e.title
}

// sqsPollModalAdapter binds the carved SQS poll modal (which takes sqs.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type sqsPollModalAdapter struct{ m *model }

var _ screenController = sqsPollModalAdapter{}

func (a sqsPollModalAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.sqsPoll.UpdatePoll(m, msg)
}

func (a sqsPollModalAdapter) view(m *model) string { return m.sqsPoll.PollView() }

func (a sqsPollModalAdapter) setSize(w, h int) { a.m.sqsPoll.Poll.SetSize(w, h) }

func (a sqsPollModalAdapter) helpBindings(m *model) []key.Binding {
	return m.sqsPoll.HelpBindings()
}
