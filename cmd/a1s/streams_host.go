package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// *model implements streams.Host: the streams cluster's facade onto the root
// model. Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ streams.Host = (*model)(nil)

// SetStatus and SetBusy are shared with browse.Host (same signatures, same
// model methods).

func (m *model) CloseStreamOverlay() { m.closeOverlay() }

// streamsPaneAdapter binds the carved pane screen (which takes streams.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type streamsPaneAdapter struct{ m *model }

var (
	_ screenController     = streamsPaneAdapter{}
	_ helpLayoutController = streamsPaneAdapter{}
)

func (a streamsPaneAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.streams.UpdatePane(m, msg)
}
func (a streamsPaneAdapter) view(m *model) string { return m.streams.PaneView() }
func (a streamsPaneAdapter) setSize(w, h int)     { a.m.streams.Pane.SetSize(w, h) }
func (a streamsPaneAdapter) helpBindings(m *model) []key.Binding {
	return m.streams.PaneHelpBindings()
}
func (a streamsPaneAdapter) helpLayout(m *model) helpLayout { return m.streams.PaneHelpLayout() }
