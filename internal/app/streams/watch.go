package streams

// The scope change watch (badge-only v1): while a scope is active, every
// member region's CloudTrail event history is polled scope-wide on a slow
// jittered cadence. New management events only raise a status badge
// ("N changes") and can be browsed through the same pane in scope-wide mode
// (the :changes command) — no row marking and no targeted refresh in v1.
// Fast-follow hook: WatchEventsMsg carries the typed events plus the scope
// key and member region, so a future row matcher consumes it directly.
//
// Cost stance: event history is free to query; the cadence keeps the worst
// case around 1-2 calls/min/region, paced through the shared 2 TPS limiter.

import (
	"context"
	"fmt"
	"math/rand"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Watch poll cadence: a fresh jittered delay in [Min, Max] per cycle so
// multi-scope/multi-pane sessions do not synchronize their polls.
const (
	WatchMinInterval = 60 * time.Second
	WatchMaxInterval = 120 * time.Second
)

// WatchPageLimit bounds one poll's LookupEvents read. One page per region
// per cycle: the newest-first order means the high-water mark always
// advances correctly; a cycle with more than a page of changes undercounts
// the badge (it reads "50+ changes" territory, not an audit log).
const WatchPageLimit = 50

// AlarmCounter counts the alarms currently in ALARM state in one region.
// awsclient.AlarmCounter (DescribeAlarms StateValue=ALARM) satisfies it;
// tests substitute a recorder.
type AlarmCounter interface {
	AlarmsInAlarm(ctx context.Context) (int, error)
}

// WatchTarget is one member region the watch polls.
type WatchTarget struct {
	RegionScopeID string
	Region        string
	Source        Source // scope-wide trail source (no resource filter), rate-keyed
	// Alarms, when wired, rides the watch lifecycle: each cycle (and the
	// initial arm) also counts the region's ALARM-state alarms for the
	// status badge. No keyed limiter: the watch cadence itself paces the
	// calls at one DescribeAlarms chain per region per 60-120s, far under
	// the service quota.
	Alarms AlarmCounter
}

// Watch is the scope change watcher's state. Cursors hold the per-region
// high-water mark (latest seen EventTime); seen holds the event IDs AT that
// mark, so the inclusive re-read of the boundary second cannot recount.
// AlarmCounts holds the latest ALARM-state count per member region — STATE,
// not a delta: the badge clears itself when alarms recover, and nothing
// "consumes" it.
type Watch struct {
	Gen         int
	ScopeKey    string
	Targets     []WatchTarget
	Cursors     map[string]time.Time
	seen        map[string]map[string]bool
	NewCount    int
	AlarmCounts map[string]int
	// Clock and Jitter are injectable for tests; nil = production defaults.
	Clock  func() time.Time
	Jitter func() time.Duration
}

// WatchTickMsg fires one watch poll cycle for generation Gen.
type WatchTickMsg struct {
	Gen int
}

// WatchEventsMsg delivers one region's poll result: the events at or after
// the region cursor, newest first as LookupEvents returns them. Shaped for
// the fast-follow row matcher: typed events + scope key + member region.
type WatchEventsMsg struct {
	Gen           int
	ScopeKey      string
	RegionScopeID string
	Region        string
	Events        []StreamEvent
	Err           error
}

// WatchAlarmsMsg delivers one region's ALARM-state count for the badge.
type WatchAlarmsMsg struct {
	Gen           int
	RegionScopeID string
	Count         int
	Err           error
}

func (w *Watch) now() time.Time {
	if w.Clock != nil {
		return w.Clock()
	}
	return time.Now().UTC()
}

func (w *Watch) delay() time.Duration {
	if w.Jitter != nil {
		return w.Jitter()
	}
	spread := WatchMaxInterval - WatchMinInterval
	return WatchMinInterval + time.Duration(rand.Int63n(int64(spread))) //nolint:gosec // jitter, not crypto
}

// StartWatch arms the watch over the active scope's member regions. A
// restart for the SAME scope key is a no-op (type switches within a scope
// keep cursors, badge, and alarm counts); a different scope resets
// everything. Cursors seed to now: the watch badges new activity, it does
// not back-fill history. Alarm counts are STATE, so a fresh arm fires an
// immediate count poll per alarm-wired region — the badge should not wait a
// full jittered cycle to reflect a scope already on fire.
func (c *Component) StartWatch(scopeKey string, targets []WatchTarget) tea.Cmd {
	w := &c.Watch
	if w.ScopeKey == scopeKey && len(w.Targets) > 0 {
		w.Targets = targets // refresh sources (clients may have re-resolved)
		return nil
	}
	w.Gen++
	w.ScopeKey = scopeKey
	w.Targets = targets
	w.NewCount = 0
	w.Cursors = make(map[string]time.Time, len(targets))
	w.seen = make(map[string]map[string]bool, len(targets))
	w.AlarmCounts = make(map[string]int, len(targets))
	now := w.now()
	for _, t := range targets {
		w.Cursors[t.RegionScopeID] = now
	}
	if len(targets) == 0 {
		return nil
	}
	// The re-armed tick stays LAST in the batch (the watch_test runCmds
	// contract: ticks are the only blocking command kind).
	cmds := alarmCountPolls(targets, w.Gen)
	cmds = append(cmds, WatchTick(w.Gen, w.delay()))
	return tea.Batch(cmds...)
}

// StopWatch tears the watch down (scope cleared/deleted): generation bump
// strands in-flight polls and pending ticks; the badges clear.
func (c *Component) StopWatch() {
	w := &c.Watch
	w.Gen++
	w.ScopeKey = ""
	w.Targets = nil
	w.Cursors = nil
	w.seen = nil
	w.NewCount = 0
	w.AlarmCounts = nil
}

// WatchTick schedules the next poll cycle.
func WatchTick(gen int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return WatchTickMsg{Gen: gen}
	})
}

// HandleWatchTick fans one LookupEvents poll (window [region cursor, now])
// and one ALARM-count poll out per member region, and re-arms the next
// cycle. The re-armed tick stays LAST in the batch (test contract).
func (c *Component) HandleWatchTick(msg WatchTickMsg) tea.Cmd {
	w := &c.Watch
	if msg.Gen != w.Gen || len(w.Targets) == 0 {
		return nil
	}
	now := w.now()
	cmds := make([]tea.Cmd, 0, 2*len(w.Targets)+1)
	for _, t := range w.Targets {
		cursor := w.Cursors[t.RegionScopeID]
		if !now.After(cursor) {
			continue
		}
		cmds = append(cmds, loadWatchEvents(t, w.Gen, w.ScopeKey, Window{Start: cursor, End: now}))
	}
	cmds = append(cmds, alarmCountPolls(w.Targets, w.Gen)...)
	cmds = append(cmds, WatchTick(w.Gen, w.delay()))
	return tea.Batch(cmds...)
}

// alarmCountPolls builds one ALARM-count poll per alarm-wired target.
func alarmCountPolls(targets []WatchTarget, gen int) []tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(targets))
	for _, t := range targets {
		if t.Alarms == nil {
			continue
		}
		cmds = append(cmds, loadAlarmCount(t, gen))
	}
	return cmds
}

// loadAlarmCount counts one region's ALARM-state alarms. Quiet, like the
// trail polls: no spinner, errors keep the previous count (the next cycle
// retries).
func loadAlarmCount(t WatchTarget, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := contextWithCallTimeout()
		defer cancel()
		count, err := t.Alarms.AlarmsInAlarm(ctx)
		return WatchAlarmsMsg{
			Gen:           gen,
			RegionScopeID: t.RegionScopeID,
			Count:         count,
			Err:           err,
		}
	}
}

// loadWatchEvents reads one region's first page of new events. Quiet: watch
// polls never arm the spinner and report no errors to the operator (the
// next cycle retries).
func loadWatchEvents(t WatchTarget, gen int, scopeKey string, window Window) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := contextWithCallTimeout()
		defer cancel()
		events, _, err := t.Source.Fetch(ctx, window, nil)
		return WatchEventsMsg{
			Gen:           gen,
			ScopeKey:      scopeKey,
			RegionScopeID: t.RegionScopeID,
			Region:        t.Region,
			Events:        events,
			Err:           err,
		}
	}
}

// HandleWatchEvents advances the region's high-water mark and counts the
// genuinely new events into the badge. Errors are dropped silently (the
// next cycle retries); stale generations are dropped entirely.
func (c *Component) HandleWatchEvents(msg WatchEventsMsg) {
	w := &c.Watch
	if msg.Gen != w.Gen || msg.Err != nil || len(msg.Events) == 0 {
		return
	}
	cursor := w.Cursors[msg.RegionScopeID]
	seen := w.seen[msg.RegionScopeID]
	high := cursor
	highSeen := map[string]bool{}
	fresh := 0
	for _, e := range msg.Events {
		switch {
		case e.Timestamp.Before(cursor):
			continue
		case e.Timestamp.Equal(cursor) && seen[e.ID]:
			continue // boundary-second re-read of an already-counted event
		}
		fresh++
		if e.Timestamp.After(high) {
			high = e.Timestamp
			highSeen = map[string]bool{}
		}
		if e.Timestamp.Equal(high) {
			highSeen[e.ID] = true
		}
	}
	if high.Equal(cursor) {
		// New events only at the old boundary second: keep prior seen ids too.
		for id := range seen {
			highSeen[id] = true
		}
	}
	if fresh == 0 {
		return
	}
	w.Cursors[msg.RegionScopeID] = high
	if w.seen == nil {
		w.seen = map[string]map[string]bool{}
	}
	w.seen[msg.RegionScopeID] = highSeen
	w.NewCount += fresh
}

// HandleWatchAlarms lands one region's ALARM-state count. Stale generations
// are dropped; errors keep the previous count silently (the next cycle
// retries) — a transient throttle must not blank a real badge.
func (c *Component) HandleWatchAlarms(msg WatchAlarmsMsg) {
	w := &c.Watch
	if msg.Gen != w.Gen || msg.Err != nil {
		return
	}
	if w.AlarmCounts == nil {
		w.AlarmCounts = map[string]int{}
	}
	w.AlarmCounts[msg.RegionScopeID] = msg.Count
}

// WatchBadge is the status-line badge text ("" when quiet).
func (c *Component) WatchBadge() string {
	if c.Watch.NewCount == 0 {
		return ""
	}
	if c.Watch.NewCount == 1 {
		return "● 1 change"
	}
	return fmt.Sprintf("● %d changes", c.Watch.NewCount)
}

// AlarmBadge is the ALARM-count badge text ("" when zero/absent — a quiet
// scope shows nothing). The count sums every member region's latest poll.
func (c *Component) AlarmBadge() string {
	total := 0
	for _, n := range c.Watch.AlarmCounts {
		total += n
	}
	if total == 0 {
		return ""
	}
	if total == 1 {
		return "▲ 1 alarm"
	}
	return fmt.Sprintf("▲ %d alarms", total)
}

// ClearWatchBadge resets the badge count (the operator opened :changes).
// The alarm badge is deliberately NOT cleared here or by :alarms — it is
// current state, not an unseen-items counter, and clears itself when the
// next poll sees the alarms recover.
func (c *Component) ClearWatchBadge() { c.Watch.NewCount = 0 }
