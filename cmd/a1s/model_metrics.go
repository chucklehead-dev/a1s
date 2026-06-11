package main

// Metrics pane entry point: the list-row `M` hotkey opens a 2×2 preset chart
// grid for the selected resource. Catalogued types only — `M` on an
// uncatalogued type is a no-op with a status note. The CloudWatch client
// resolves through the row's origin scope (group rows fetch through their
// member region, never the group), and the one batched GetMetricData call is
// rate-keyed by the same detail bucket as the other read lanes.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/metrics"
)

// metricsAvailable reports whether the selected list row can open the metrics
// pane: browsing a catalogued type with a row selected.
func (m *model) metricsAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if !metrics.HasType(m.aws.typeName) {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openMetrics opens the metrics pane on the selected row. An uncatalogued type
// is a no-op with a status note (the `M` key falls through to nothing).
func (m *model) openMetrics() tea.Cmd {
	if m.state != screenResourceList || m.aws == nil {
		return nil
	}
	if !metrics.HasType(m.aws.typeName) {
		m.status = "no metrics catalogued for " + m.aws.typeName
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return nil
	}
	getter, err := m.metricsGetterForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open metrics", err, m.resourceErrorFields("GetMetricData", m.aws.typeName, ref.Scope)...)
		return nil
	}
	load := m.metrics.OpenPane(getter, m.metrics.Session.MetricLimiter, m.detailRateKeyForScope(ref.Scope), m.aws.typeName, ref.Identifier)
	m.setOverlay(overlayMetrics)
	m.status = ""
	if load == nil {
		// Every preset's dimensions failed to derive — pane shows the
		// explanatory state without a call.
		return nil
	}
	return tea.Batch(m.SetBusy(true), load)
}

// metricsHelpBindings is the list screen's metrics hotkey for the help header:
// shown only for catalogued types.
func (m *model) metricsHelpBindings() []key.Binding {
	if m.aws != nil && metrics.HasType(m.aws.typeName) {
		return []key.Binding{m.browse.Session.Keys.Metrics}
	}
	return nil
}
