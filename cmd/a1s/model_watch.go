package main

// Scope change watch wiring (badge-only v1): the watch arms when a target
// activates, polls every member region's CloudTrail event history through
// the shared 2 TPS limiter, raises the status badge, and tears down on
// scope switch/teardown. The :changes palette command opens the event
// pane scope-wide and clears the badge.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// activeWatchMembers are the member region runtimes of the active target:
// the single region scope, or every group member.
func (m *model) activeWatchMembers() []*contexts.RegionRuntime {
	if m.activeRegionScope != nil {
		return []*contexts.RegionRuntime{m.activeRegionScope}
	}
	return m.activeGroupMembers
}

// scopeWatchTargets builds one scope-wide, rate-keyed trail source per
// member region. The providers seam substitutes the lister in tests.
func (m *model) scopeWatchTargets() []streams.WatchTarget {
	members := m.activeWatchMembers()
	targets := make([]streams.WatchTarget, 0, len(members))
	for _, rt := range members {
		lister := rt.TrailEventsLister()
		if m.providers.trail != nil {
			lister = m.providers.trail(m.aws)
		}
		targets = append(targets, streams.WatchTarget{
			RegionScopeID: string(rt.ID()),
			Region:        rt.Region(),
			Source: streams.TrailSource{
				Lister:   lister,
				PageSize: streams.WatchPageLimit,
				Limiter:  m.streams.Session.TrailLimiter,
				RateKey:  m.detailRateKeyForScope(resourceContextBrowseScope(rt.ID())),
			},
			// The ALARM-count badge rides the same lifecycle: armed with the
			// watch, re-polled each cycle, cleared on scope switch/teardown.
			Alarms: m.alarmCounterForRuntime(rt),
		})
	}
	return targets
}

// startScopeWatch (re)arms the watch for the active target. Re-activation
// of the SAME scope (a type switch) keeps cursors and badge.
func (m *model) startScopeWatch() tea.Cmd {
	targets := m.scopeWatchTargets()
	if len(targets) == 0 {
		m.streams.StopWatch()
		return nil
	}
	return m.streams.StartWatch(m.browseScopeKey(), targets)
}

// openScopeChanges is the :changes command: the event pane in scope-wide
// trail mode (every member region's event history merged), clearing the
// badge the watch raised.
func (m *model) openScopeChanges() tea.Cmd {
	targets := m.scopeWatchTargets()
	if len(targets) == 0 {
		m.status = "⚠ changes needs an active scope"
		return nil
	}
	sources := make([]streams.Source, 0, len(targets))
	for _, t := range targets {
		sources = append(sources, t.Source)
	}
	var src streams.Source = sources[0]
	if len(sources) > 1 {
		src = streams.CompositeSource{Sources: sources}
	}
	m.streams.ClearWatchBadge()
	return m.openEventStream(streams.KindTrail, src, m.scopeChangesLabel())
}

// scopeChangesLabel names the scope-wide pane target: the active scope's
// alias (group alias, or the region scope's alias/id).
func (m *model) scopeChangesLabel() string {
	if m.activeGroupScopeID != "" {
		return m.groupAlias()
	}
	if m.activeRegionScope != nil {
		return firstNonEmpty(m.activeRegionScope.Alias(), string(m.activeRegionScope.ID()))
	}
	return "scope"
}
