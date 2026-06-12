package main

// :alarms command + ALARM-count badge tests: palette dispatch, scope-wide
// pane state, badge rendering in the activity slot, and the lifecycle ride
// on the scope watch (start/stop/scope-switch/stale). Pure-state tier —
// watch polls are commands that get discarded; counts arrive as messages.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
)

type fakeAlarmHistoryLister struct{}

func (fakeAlarmHistoryLister) DescribeAlarmHistory(context.Context, awsclient.AlarmHistoryQuery) (awsclient.AlarmHistoryPage, error) {
	return awsclient.AlarmHistoryPage{}, nil
}

type fakeAlarmCounter struct{ count int }

func (f fakeAlarmCounter) AlarmsInAlarm(context.Context) (int, error) { return f.count, nil }

// alarmModel is watchingModel with the alarm seams stubbed.
func alarmModel(t *testing.T) model {
	t.Helper()
	m := browsingStreams(t, "AWS::EC2::Instance")
	m.providers.alarmHistory = func(*awsSession) alarmHistoryLister { return fakeAlarmHistoryLister{} }
	m.providers.alarmCounter = func(*awsSession) alarmCounterAPI { return fakeAlarmCounter{count: 0} }
	if cmd := m.startScopeWatch(); cmd == nil {
		t.Fatal("startScopeWatch did not arm the watch for an active region scope")
	}
	return m
}

func alarmCount(m *model, region string, n int) streams.WatchAlarmsMsg {
	return streams.WatchAlarmsMsg{Gen: m.streams.Watch.Gen, RegionScopeID: region, Count: n}
}

func TestAlarmsCommandOpensScopeWidePane(t *testing.T) {
	m := alarmModel(t)
	cmd := m.openScopeAlarms()
	if cmd == nil {
		t.Fatal(":alarms returned no command with an active scope")
	}
	if m.overlay != overlayEventStream {
		t.Fatalf("overlay = %v, want overlayEventStream", m.overlay)
	}
	if m.streams.Pane.Kind != streams.KindAlarms {
		t.Fatalf("pane kind = %v, want alarms", m.streams.Pane.Kind)
	}
	if got := m.streams.Pane.Target; got != "east" {
		t.Fatalf("pane target = %q, want the scope alias", got)
	}
	// Alarm history opens at the wider trail default window.
	if m.streams.Pane.Preset != streams.DefaultTrailPreset {
		t.Fatalf("alarms preset = %d, want %d", m.streams.Pane.Preset, streams.DefaultTrailPreset)
	}
	if _, ok := m.streams.Pane.Source.(streams.AlarmsSource); !ok {
		t.Fatalf("pane source = %#v, want a single-region AlarmsSource", m.streams.Pane.Source)
	}
	// Opening :alarms must NOT clear the alarm badge (state, not a counter).
	m.streams.HandleWatchAlarms(alarmCount(&m, "east", 2))
	_ = m.openScopeAlarms()
	if m.streams.AlarmBadge() == "" {
		t.Fatal(":alarms cleared the ALARM-state badge")
	}
}

func TestAlarmsCommandIsRegisteredBuiltin(t *testing.T) {
	if _, ok := builtinCommandByAlias("alarms"); !ok {
		t.Fatal("alarms is not a registered built-in command")
	}
	m := alarmModel(t)
	if cmd := m.resourceType.runBuiltInCommand(&m, "alarms"); cmd == nil {
		t.Fatal("palette dispatch of :alarms returned no command")
	}
	if m.overlay != overlayEventStream {
		t.Fatal("palette dispatch did not open the pane")
	}
	if m.streams.Pane.Kind != streams.KindAlarms {
		t.Fatalf("pane kind = %v, want alarms", m.streams.Pane.Kind)
	}
}

func TestAlarmsCommandNeedsActiveScope(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.openScopeAlarms(); cmd != nil {
		t.Fatal(":alarms opened a pane with no active scope")
	}
	if m.status == "" {
		t.Fatal("no status hint for :alarms without a scope")
	}
}

func TestAlarmBadgeRendersBesideWatchBadge(t *testing.T) {
	m := alarmModel(t)
	if strings.Contains(frame(m), "alarm") {
		t.Fatal("badge rendered before any count arrived")
	}
	// A zero count keeps the slot quiet (zero shows nothing).
	m = step(m, alarmCount(&m, "east", 0))
	if strings.Contains(frame(m), "alarm") {
		t.Fatal("zero ALARM count rendered a badge")
	}
	m = step(m, alarmCount(&m, "east", 2))
	if !strings.Contains(frame(m), "▲ 2 alarms") {
		t.Fatalf("activity slot does not show the alarm badge:\n%s", frame(m))
	}
	// Both badges share the slot: alarms beside changes.
	m = step(m, watchEvents(&m, 3))
	if !strings.Contains(frame(m), "▲ 2 alarms  ● 3 changes") {
		t.Fatalf("badges not side by side:\n%s", frame(m))
	}
	// Loading text wins the slot.
	m.browse.List.Loading = true
	if strings.Contains(frame(m), "alarm") {
		t.Fatal("alarm badge displaced live loading text")
	}
}

func TestAlarmBadgeRidesWatchLifecycle(t *testing.T) {
	m := alarmModel(t)
	m = step(m, alarmCount(&m, "east", 2))
	if m.streams.AlarmBadge() == "" {
		t.Fatal("setup: badge not raised")
	}
	gen := m.streams.Watch.Gen

	// A different scope re-arms the watch and clears the count.
	m.activeRegionScope = contexts.NewRegionRuntime(
		config.RegionScope{ID: "west", Alias: "west", CredentialID: "sdk", Region: "us-west-2"},
		staticProvider("sdk-key"),
		contexts.CredentialIdentity{CredentialID: "sdk", AccountID: "111111111111"},
	)
	m.browseRegionScopeID = "west"
	if cmd := m.startScopeWatch(); cmd == nil {
		t.Fatal("scope switch did not re-arm the watch")
	}
	if m.streams.AlarmBadge() != "" {
		t.Fatal("scope switch kept the old scope's alarm badge")
	}
	// A count from the OLD scope's generation is dropped.
	m = step(m, streams.WatchAlarmsMsg{Gen: gen, RegionScopeID: "east", Count: 9})
	if m.streams.AlarmBadge() != "" {
		t.Fatal("stale alarm count badged the new scope")
	}

	// Teardown clears the badge with the rest of the watch state.
	m = step(m, alarmCount(&m, "west", 1))
	if m.streams.AlarmBadge() != "▲ 1 alarm" {
		t.Fatalf("badge = %q, want the singular grammar", m.streams.AlarmBadge())
	}
	m.clearActiveContextAfterDelete()
	if m.streams.AlarmBadge() != "" {
		t.Fatal("teardown kept the alarm badge")
	}
}

func TestAlarmBadgeFrameGolden(t *testing.T) {
	m := alarmModel(t)
	m = step(m, alarmCount(&m, "east", 2))
	assertGolden(t, "list/alarm_badge", frame(m))
}

// fixedAlarmEvents is a deterministic transition history for the pane golden.
func fixedAlarmEvents() []streams.StreamEvent {
	t0 := time.Date(2026, 6, 10, 9, 30, 0, 0, time.UTC)
	mk := func(ts time.Time, alarm, summary string) streams.StreamEvent {
		return streams.StreamEvent{
			ID: alarm + "|" + ts.Format(time.RFC3339Nano), Timestamp: ts,
			Kind: streams.KindAlarms, Actor: alarm, Summary: summary,
			Detail: `{"newState":{"stateValue":"ALARM"},"oldState":{"stateValue":"OK"}}`,
		}
	}
	return []streams.StreamEvent{
		mk(t0, "high-cpu-prod", "Alarm updated from OK to ALARM"),
		mk(t0.Add(20*time.Minute), "high-cpu-prod", "Alarm updated from ALARM to OK"),
		mk(t0.Add(time.Hour), "queue-depth-prod", "Alarm updated from OK to ALARM"),
	}
}

func TestEventStreamAlarmsPaneGolden(t *testing.T) {
	m := alarmModel(t)
	_ = m.openScopeAlarms()
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedAlarmEvents(), Window: m.streams.Pane.Window})
	assertGolden(t, "event_stream_alarms_pane", frame(m))
}
