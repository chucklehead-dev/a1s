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

// metricsCatalog is the resolved catalog threaded through the metrics cluster
// Session; metricsAvailable/openMetrics/metricsHelpBindings consult this
// instance rather than the former package-level map.
func (m *model) metricsCatalog() metrics.Catalog { return m.metrics.Session.Catalog }

// metricsAvailable reports whether the selected list row can open the metrics
// pane: browsing a catalogued type with a row selected.
func (m *model) metricsAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if !m.metricsCatalog().HasType(m.aws.typeName) {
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
	views := m.metricsCatalog().ViewsForType(m.aws.typeName)
	if len(views) == 0 {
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
	load := m.metrics.OpenPane(metrics.OpenParams{
		Getter:     getter,
		Limiter:    m.metrics.Session.MetricLimiter,
		RateKey:    m.detailRateKeyForScope(ref.Scope),
		Views:      views,
		Target:     ref.Identifier,
		Identifier: ref.Identifier,
		TypeName:   m.aws.typeName,
		Scope:      m.metricsScopeTokens(ref.Scope),
	})
	m.setOverlay(overlayMetrics)
	m.status = ""
	if load == nil {
		// Every chart's dimensions failed to resolve — pane shows the
		// explanatory state without a call.
		return nil
	}
	return tea.Batch(m.SetBusy(true), load)
}

// metricsScopeTokens resolves the {region}/{accountId} scope tokens for a
// browse scope through the same origin resolution the header uses. Empty values
// leave any referencing chart to drop (it is never queried bogus).
func (m *model) metricsScopeTokens(scope browseScope) metrics.ScopeTokens {
	origin := m.originForScope(scope)
	return metrics.ScopeTokens{Region: origin.Region, AccountID: origin.AccountID}
}

// metricsHelpBindings is the list screen's metrics hotkey for the help header:
// shown only for catalogued types.
func (m *model) metricsHelpBindings() []key.Binding {
	if m.aws != nil && m.metricsCatalog().HasType(m.aws.typeName) {
		return []key.Binding{m.browse.Session.Keys.Metrics}
	}
	return nil
}

// openCustomMetrics opens a free-standing custom metric view (`:metrics
// <name>`) against the active REGION scope. A custom view is one batched call
// for one target, so a group scope is refused with a status hint (fanning one
// view across members would break the one-batched-call invariant and the
// single-target pane model). An unknown view name lists the configured set.
func (m *model) openCustomMetrics(name string) tea.Cmd {
	view, ok := m.metricsCatalog().Custom(name)
	if !ok {
		m.status = "⚠ unknown metric view: " + name + " — " + metricsCommandUsage(m)
		return nil
	}
	scope, ok := m.activeRegionMetricsScope()
	if !ok {
		m.status = "⚠ custom metric views need a region scope — switch scope first"
		return nil
	}
	getter, err := m.metricsGetterForScope(scope)
	if err != nil {
		m.showErrorModal("Could not open metrics", err, m.resourceErrorFields("GetMetricData", name, scope)...)
		return nil
	}
	load := m.metrics.OpenPane(metrics.OpenParams{
		Getter:  getter,
		Limiter: m.metrics.Session.MetricLimiter,
		RateKey: m.detailRateKeyForScope(scope),
		Views:   []metrics.ResolvedView{view},
		Target:  name,
		// A custom view has no row identifier — only scope tokens resolve.
		Scope: m.metricsScopeTokens(scope),
	})
	m.setOverlay(overlayMetrics)
	m.status = ""
	if load == nil {
		// Every chart's dimensions failed to resolve — pane shows the
		// explanatory state without a call.
		return nil
	}
	return tea.Batch(m.SetBusy(true), load)
}

// activeRegionMetricsScope returns the active scope as a region browse scope,
// reporting ok=false when the active scope is a group (or none) — custom views
// run against a single region only.
func (m *model) activeRegionMetricsScope() (browseScope, bool) {
	if m.activeGroupScopeID != "" {
		return browseScope{}, false
	}
	if m.activeRegionScope != nil {
		return resourceContextBrowseScope(m.activeRegionScope.ID()), true
	}
	if m.browseRegionScopeID != "" {
		return resourceContextBrowseScope(m.browseRegionScopeID), true
	}
	return browseScope{}, false
}
