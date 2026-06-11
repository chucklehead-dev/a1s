package main

// Event-stream pane entry points: the list-row `l` (CloudWatch logs, gated
// to log-capable types) and `H` (CloudTrail history, any row) hotkeys.
// Source clients resolve through the row's origin scope (group rows fetch
// through their member region, never the group), and the CloudTrail source
// shares the cluster's 2 TPS keyed limiter.

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// logStreamAvailable reports whether the selected list row can open the
// logs pane: browsing a log-capable type with a row selected.
func (m *model) logStreamAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if _, ok := streams.LogGroupForType(m.aws.typeName, "x"); !ok {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openLogStream opens the event-stream pane on the selected row's log group.
func (m *model) openLogStream() tea.Cmd {
	if !m.logStreamAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	group, ok := streams.LogGroupForType(m.aws.typeName, ref.Identifier)
	if !ok {
		return nil
	}
	lister, err := m.logEventsListerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open logs", err, m.resourceErrorFields("FilterLogEvents", m.aws.typeName, ref.Scope)...)
		return nil
	}
	// A live-tail resolution failure is non-fatal: the pane follows by poll.
	tailer, _ := m.liveTailStarterForScope(ref.Scope)
	src := streams.LogsSource{
		Lister:   lister,
		Tailer:   tailer,
		Group:    group,
		PageSize: m.browse.Session.FetchCfg.PageSize * 25, // log pages are cheap rows, not resources
	}
	return m.openEventStream(streams.KindLogs, src, group)
}

// openTrailStream opens the pane on the selected row's CloudTrail history
// (LookupEvents with the row identifier as the ResourceName attribute).
func (m *model) openTrailStream() tea.Cmd {
	if m.state != screenResourceList || m.aws == nil {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return nil
	}
	lister, err := m.trailEventsListerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open history", err, m.resourceErrorFields("LookupEvents", m.aws.typeName, ref.Scope)...)
		return nil
	}
	src := streams.TrailSource{
		Lister:       lister,
		ResourceName: ref.Identifier,
		Limiter:      m.streams.Session.TrailLimiter,
		RateKey:      m.detailRateKeyForScope(ref.Scope),
	}
	return m.openEventStream(streams.KindTrail, src, ref.Identifier)
}

// streamHelpBindings are the list screen's event-stream hotkeys for the
// help header: history always, logs only for log-capable types.
func (m *model) streamHelpBindings() []key.Binding {
	var bindings []key.Binding
	if m.aws != nil {
		if _, ok := streams.LogGroupForType(m.aws.typeName, "x"); ok {
			bindings = append(bindings, m.browse.Session.Keys.Logs)
		}
	}
	return append(bindings, m.browse.Session.Keys.History)
}

// openEventStream flips the overlay and starts the pane's first window load.
func (m *model) openEventStream(kind streams.Kind, src streams.Source, target string) tea.Cmd {
	load := m.streams.OpenPane(kind, src, target)
	m.setOverlay(overlayEventStream)
	m.status = ""
	return tea.Batch(m.SetBusy(true), load)
}
