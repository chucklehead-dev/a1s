package main

// The :alarms command (stream sources wave): the scope change watch's second
// companion. Where :changes opens the scope's CloudTrail history, :alarms
// opens the scope's CloudWatch alarm state-transition history — every member
// region's DescribeAlarmHistory (StateUpdate items) merged into the shared
// event-stream pane, windowed like the trail feed. The pane's peek shows
// each transition's raw HistoryData JSON.
//
// The ALARM-count badge ("▲ N alarms") is NOT cleared by opening :alarms —
// unlike the change badge it is current state, re-polled on the watch
// cadence, and clears itself when the alarms recover.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
)

// alarmsPaneTitle labels the :alarms pane target with the scope alias.
func (m *model) alarmsPaneTitle() string { return m.scopeChangesLabel() }

// openScopeAlarms is the :alarms command: the event pane on the active
// scope's alarm-state-transition history (every member region merged),
// mirroring openScopeChanges.
func (m *model) openScopeAlarms() tea.Cmd {
	members := m.activeWatchMembers()
	if len(members) == 0 {
		m.status = "⚠ alarms needs an active scope"
		return nil
	}
	sources := make([]streams.Source, 0, len(members))
	for _, rt := range members {
		sources = append(sources, streams.AlarmsSource{
			Lister:   m.alarmHistoryListerForRuntime(rt),
			PageSize: streams.WatchPageLimit,
		})
	}
	var src streams.Source = sources[0]
	if len(sources) > 1 {
		src = streams.CompositeSource{Sources: sources}
	}
	return m.openEventStream(streams.KindAlarms, src, m.alarmsPaneTitle())
}
