package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	svcsns "github.com/chucklehead-dev/a1s/internal/app/svc/sns"
)

// *model implements svcsns.Host: the SNS cluster's facade onto the root model.
// Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ svcsns.Host = (*model)(nil)

// SetStatus and SetBusy are shared with other host facades (same signatures,
// same model methods).

func (m *model) CloseSNSOverlay() { m.closeOverlay() }

func (m *model) ShowSNSError(title, detail string) {
	m.showErrorModal(title, &snsStringError{title: title, detail: detail})
}

// snsStringError adapts a bare string pair to the error interface for
// showErrorModal (which expects an error value for %v formatting).
type snsStringError struct {
	title  string
	detail string
}

func (e *snsStringError) Error() string {
	if e.detail != "" {
		return e.detail
	}
	return e.title
}

// snsPublishAdapter binds the carved SNS publish modal (which takes svcsns.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type snsPublishAdapter struct{ m *model }

var _ screenController = snsPublishAdapter{}

func (a snsPublishAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.snsPublish.UpdatePublish(m, msg)
}

func (a snsPublishAdapter) view(m *model) string { return m.snsPublish.PublishView() }

func (a snsPublishAdapter) setSize(w, h int) { a.m.snsPublish.Publish.SetSize(w, h) }

func (a snsPublishAdapter) helpBindings(m *model) []key.Binding {
	return m.snsPublish.HelpBindings()
}
