package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/metrics"
)

// *model implements metrics.Host: the metrics cluster's facade onto the root
// model. Every method is a one-line delegation to an existing model method —
// growth beyond that is facade leak (see docs/ARCHITECTURE.md).
var _ metrics.Host = (*model)(nil)

// SetStatus and SetBusy are shared with browse.Host (same signatures, same
// model methods).

func (m *model) CloseMetricsOverlay() { m.closeOverlay() }

// metricsPaneAdapter binds the carved pane screen (which takes metrics.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type metricsPaneAdapter struct{ m *model }

var (
	_ screenController     = metricsPaneAdapter{}
	_ helpLayoutController = metricsPaneAdapter{}
)

func (a metricsPaneAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	return m.metrics.UpdatePane(m, msg)
}
func (a metricsPaneAdapter) view(m *model) string { return m.metrics.PaneView() }
func (a metricsPaneAdapter) setSize(w, h int)     { a.m.metrics.Pane.SetSize(w, h) }
func (a metricsPaneAdapter) helpBindings(m *model) []key.Binding {
	return m.metrics.PaneHelpBindings()
}
func (a metricsPaneAdapter) helpLayout(m *model) helpLayout { return m.metrics.PaneHelpLayout() }
