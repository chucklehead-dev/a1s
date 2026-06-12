package main

import (
	"os"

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

// produceSQSFromFile reads the picked file and sends its bytes as a message.
// The read-only gate already fired before the picker opened (sqsPollModalAdapter).
// A read error surfaces as status — no editor, no reopen. The overlay was
// closed by the picker flow before this runs, so the SQS poll modal is visible
// again (and may open the inline FIFO group-id prompt).
func (m *model) produceSQSFromFile(path string) tea.Cmd {
	body, err := os.ReadFile(path)
	if err != nil {
		m.status = "⚠ could not read file: " + err.Error()
		return nil
	}
	return m.sqsPoll.SendFromFile(m, body)
}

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
	// U = send from a picked local file: a MUTATION, read-only-gated app-side
	// before the shared filepicker opens. Only meaningful in the results phase
	// (a message list is shown); the cluster owns ctrl+s save and '+' produce.
	if km, ok := msg.(tea.KeyPressMsg); ok && km.String() == "U" {
		if m.sqsPoll.Poll.Phase == sqs.PhaseResults {
			if m.readOnlyGate() {
				return nil
			}
			return m.openFilePicker(filePickerSQS)
		}
	}
	return m.sqsPoll.UpdatePoll(m, msg)
}

func (a sqsPollModalAdapter) view(m *model) string { return m.sqsPoll.PollView() }

func (a sqsPollModalAdapter) setSize(w, h int) { a.m.sqsPoll.Poll.SetSize(w, h) }

func (a sqsPollModalAdapter) helpBindings(m *model) []key.Binding {
	return m.sqsPoll.HelpBindings()
}
