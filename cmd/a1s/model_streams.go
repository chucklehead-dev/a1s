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

// logStreamAvailable reports whether the selected list row can open the logs
// pane: a row is selected and its log group is resolvable — either by naming
// convention (immediate) or from the row's cached detail properties.
func (m *model) logStreamAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.browse.List.SelectedID() == "" {
		return false
	}
	return m.logsReachableForSelected()
}

// logsReachableForSelected drives the `l` dispatch gate (registry Applies): a
// convention-log-capable type resolves from the identifier alone, otherwise the
// selected row's cached detail properties are scanned for a configured/custom
// log group (Step Functions, ECS, MWAA, custom Lambda/CodeBuild groups). The
// property path needs detail to be loaded — the common case under prefetch; off
// it, `l` falls through to its column-pan meaning.
func (m *model) logsReachableForSelected() bool {
	if m.aws == nil {
		return false
	}
	if logCapableType(m.aws.typeName) {
		return true
	}
	if raw, ok := m.selectedRowProps(); ok {
		if _, ok := streams.LogGroupFromProperties(raw); ok {
			return true
		}
	}
	return false
}

// selectedRowProps returns the selected list row's cached detail properties
// JSON, when a detail fetch for it has completed. Property-derived log groups
// live in the full GetResource state, so they are only resolvable once detail
// is cached.
func (m *model) selectedRowProps() (string, bool) {
	if m.aws == nil || m.fetch == nil {
		return "", false
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return "", false
	}
	return m.fetch.Cached(ref.Scope.CacheKey(), m.aws.typeName, ref.Identifier)
}

// selectedLogGroup resolves the CloudWatch log group for the selected row: the
// naming convention first (immediate, identifier-based), then a scan of the
// row's cached detail properties for a configured/custom group.
func (m *model) selectedLogGroup(identifier string) (string, bool) {
	if g, ok := streams.LogGroupForType(m.aws.typeName, identifier); ok {
		return g, true
	}
	if raw, ok := m.selectedRowProps(); ok {
		return streams.LogGroupFromProperties(raw)
	}
	return "", false
}

// openLogStream opens the event-stream pane on the selected row's log group.
func (m *model) openLogStream() tea.Cmd {
	if !m.logStreamAvailable() {
		return nil
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	group, ok := m.selectedLogGroup(ref.Identifier)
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

// cfnStackTypeName gates the stack-events drill: enter on this type's rows
// opens the stack's DescribeStackEvents history in the event-stream pane.
const cfnStackTypeName = "AWS::CloudFormation::Stack"

// dispatchStackEvents adapts openStackEventsStream to the registry Factory
// shape. The type gate already passed via Applies; a missing selection falls
// through (handled=false), mirroring the other enter-drill entries.
func (m *model) dispatchStackEvents() (tea.Cmd, bool) {
	if m.state != screenResourceList || m.browse.List.SelectedID() == "" {
		return nil, false
	}
	return m.openStackEventsStream(), true
}

// openStackEventsStream opens the pane on the selected stack's
// DescribeStackEvents history (timestamp / logical resource id / resource
// status; the status reason rides the peek detail). The lister resolves
// through the row's origin scope, like the trail/logs sources.
func (m *model) openStackEventsStream() tea.Cmd {
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return nil
	}
	lister, err := m.stackEventsListerForScope(ref.Scope)
	if err != nil {
		m.showErrorModal("Could not open stack events", err, m.resourceErrorFields("DescribeStackEvents", m.aws.typeName, ref.Scope)...)
		return nil
	}
	src := streams.StackEventsSource{
		Lister:    lister,
		StackName: ref.Identifier,
	}
	return m.openEventStream(streams.KindStack, src, ref.Identifier)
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
