package streams

// Alarm-count badge tests: the count rides the scope watch lifecycle —
// armed (with an immediate poll) on StartWatch, re-polled each tick, kept on
// same-scope re-arms, cleared by StopWatch/scope switches, stale-guarded by
// the watch generation. Injected clock/jitter; no wall-clock sleeps.

import (
	"context"
	"testing"
	"time"
)

// recordingAlarmCounter counts AlarmsInAlarm calls and returns a canned count.
type recordingAlarmCounter struct {
	count int
	err   error
	calls int
}

func (r *recordingAlarmCounter) AlarmsInAlarm(context.Context) (int, error) {
	r.calls++
	return r.count, r.err
}

// alarmTargets wires one alarm counter per recording source.
func alarmTargets(counters ...*recordingAlarmCounter) []WatchTarget {
	sources := make([]*recordingSource, len(counters))
	for i := range counters {
		sources[i] = &recordingSource{}
	}
	targets := watchTargets(sources...)
	for i := range targets {
		targets[i].Alarms = counters[i]
	}
	return targets
}

func TestStartWatchFiresImmediateAlarmPolls(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	east := &recordingAlarmCounter{count: 2}
	west := &recordingAlarmCounter{count: 1}

	msgs, ticks := runCmds(t, c.StartWatch("groupContext:g1", alarmTargets(east, west)))
	if ticks != 1 {
		t.Fatalf("tick count = %d, want 1 (kept last in the batch)", ticks)
	}
	if len(msgs) != 2 {
		t.Fatalf("immediate alarm polls = %d, want one per member region", len(msgs))
	}
	for _, msg := range msgs {
		am, ok := msg.(WatchAlarmsMsg)
		if !ok {
			t.Fatalf("arm message %T, want WatchAlarmsMsg", msg)
		}
		c.HandleWatchAlarms(am)
	}
	if got := c.AlarmBadge(); got != "▲ 3 alarms" {
		t.Fatalf("badge = %q, want the regions summed", got)
	}
	if east.calls != 1 || west.calls != 1 {
		t.Fatalf("counter calls = %d/%d, want one immediate poll each", east.calls, west.calls)
	}

	// Same-scope re-arm (a type switch) keeps the counts and fires nothing.
	if cmd := c.StartWatch("groupContext:g1", alarmTargets(east, west)); cmd != nil {
		t.Fatal("same-scope re-arm fired duplicate polls")
	}
	if c.AlarmBadge() != "▲ 3 alarms" {
		t.Fatal("same-scope re-arm dropped the alarm counts")
	}
}

func TestWatchTickRepollsAlarmCounts(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	counter := &recordingAlarmCounter{count: 1}
	_, _ = runCmds(t, c.StartWatch("resourceContext:east", alarmTargets(counter)))

	now = now.Add(90 * time.Second)
	counter.count = 0 // the alarm recovered between cycles
	msgs, ticks := runCmds(t, c.HandleWatchTick(WatchTickMsg{Gen: c.Watch.Gen}))
	if ticks != 1 {
		t.Fatalf("tick re-arm count = %d, want 1", ticks)
	}
	// One trail poll + one alarm poll for the single region.
	var alarmMsgs int
	for _, msg := range msgs {
		if am, ok := msg.(WatchAlarmsMsg); ok {
			alarmMsgs++
			c.HandleWatchAlarms(am)
		}
	}
	if alarmMsgs != 1 {
		t.Fatalf("alarm polls per tick = %d, want 1", alarmMsgs)
	}
	if c.AlarmBadge() != "" {
		t.Fatalf("badge = %q after recovery, want empty (zero shows nothing)", c.AlarmBadge())
	}
}

func TestAlarmCountLifecycleAndStaleGuards(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	counter := &recordingAlarmCounter{count: 2}
	_, _ = runCmds(t, c.StartWatch("resourceContext:east", alarmTargets(counter)))
	gen := c.Watch.Gen
	region := "scope-us-east-1"

	c.HandleWatchAlarms(WatchAlarmsMsg{Gen: gen, RegionScopeID: region, Count: 2})
	if c.AlarmBadge() != "▲ 2 alarms" {
		t.Fatalf("badge = %q", c.AlarmBadge())
	}

	// A poll error keeps the previous count (the next cycle retries).
	c.HandleWatchAlarms(WatchAlarmsMsg{Gen: gen, RegionScopeID: region, Count: 0, Err: errFake("throttled")})
	if c.AlarmBadge() != "▲ 2 alarms" {
		t.Fatal("a transient poll error blanked the badge")
	}

	// A stale generation is dropped entirely.
	c.HandleWatchAlarms(WatchAlarmsMsg{Gen: gen - 1, RegionScopeID: region, Count: 9})
	if c.AlarmBadge() != "▲ 2 alarms" {
		t.Fatal("a stale-generation count landed")
	}

	// The singular grammar.
	c.HandleWatchAlarms(WatchAlarmsMsg{Gen: gen, RegionScopeID: region, Count: 1})
	if c.AlarmBadge() != "▲ 1 alarm" {
		t.Fatalf("badge = %q, want singular", c.AlarmBadge())
	}

	// A scope switch resets the counts with the rest of the watch state.
	_, _ = runCmds(t, c.StartWatch("resourceContext:west", alarmTargets(counter)))
	if c.AlarmBadge() != "" {
		t.Fatal("scope switch kept the old scope's alarm badge")
	}

	// StopWatch clears everything.
	c.HandleWatchAlarms(WatchAlarmsMsg{Gen: c.Watch.Gen, RegionScopeID: region, Count: 3})
	c.StopWatch()
	if c.AlarmBadge() != "" {
		t.Fatal("StopWatch kept the alarm badge")
	}
}

func TestWatchWithoutAlarmCountersFansNoAlarmPolls(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	src := &recordingSource{}
	// StartWatch with no counters returns the bare tick (do not execute it:
	// tea.Tick sleeps); the tick's fan-out is where polls would appear.
	if cmd := c.StartWatch("resourceContext:east", watchTargets(src)); cmd == nil {
		t.Fatal("StartWatch did not arm")
	}
	now = now.Add(90 * time.Second)
	msgs, _ := runCmds(t, c.HandleWatchTick(WatchTickMsg{Gen: c.Watch.Gen}))
	for _, msg := range msgs {
		if _, ok := msg.(WatchAlarmsMsg); ok {
			t.Fatal("alarm poll fired for a target without a counter")
		}
	}
	if c.AlarmBadge() != "" {
		t.Fatal("counter-less watch raised an alarm badge")
	}
}
