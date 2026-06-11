package main

// Row-staleness matching: when a WatchEventsMsg arrives for the active scope,
// intersect its typed Resources[] against the loaded browse rows and mark hits
// with a visible staleness indicator.  ctrl+r refresh and scope/type switches
// clear all markers (a full reload makes them moot; stale-guard by watch scope
// key prevents events from a previous scope from marking current rows).

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// handleWatchEventsMarker runs AFTER the badge handler (which has already
// stale-guarded by watch generation and scope key). It further checks that the
// watch scope key matches the current browse scope key — events for a previous
// scope must never mark current rows — and that there is an active resource
// type to compare against. On a match it marks the affected rows and updates
// the status line notice.
func (m *model) handleWatchEventsMarker(msg streams.WatchEventsMsg) {
	// Scope guard: the watch scope key must equal the live browse scope key.
	// This is the stale-guard beyond the watch generation: a scope switch bumps
	// the watch generation but this extra check catches in-flight polls issued
	// before the generation change landed.
	if msg.ScopeKey != m.browseScopeKey() {
		return
	}
	// No active resource type: nothing to match.
	if m.aws == nil || m.aws.typeName == "" {
		return
	}
	// Only mark when we are on a browse screen (list or detail): the resource
	// list is the only place staleness markers render.
	if m.state != screenResourceList && m.state != screenResourceDetail {
		return
	}
	typeName := m.aws.typeName
	ids := streams.MatchEventResources(msg.Events, typeName, m.browse.List.IDIndex)
	if len(ids) == 0 {
		return
	}
	m.browse.List.MarkStale(m, ids)
}

// handleWatchEvents raises the change-watch badge for new CloudTrail events and
// marks loaded rows those events touched. Split from Update to hold its funlen
// budget; both effects share the WatchEventsMsg.
func (m *model) handleWatchEvents(msg streams.WatchEventsMsg) tea.Cmd {
	// Badge: count new management events and raise the status badge.
	m.streams.HandleWatchEvents(msg)
	// Row-staleness marker: intersect event Resources[] against loaded rows
	// for the active type; mark hits with a dim "·" in the identifier cell.
	m.handleWatchEventsMarker(msg)
	return nil
}
