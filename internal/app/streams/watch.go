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

// WatchTarget is one member region the watch polls.
type WatchTarget struct {
	RegionScopeID string
	Region        string
	Source        Source // scope-wide trail source (no resource filter), rate-keyed
}

// Watch is the scope change watcher's state. Cursors hold the per-region
// high-water mark (latest seen EventTime); seen holds the event IDs AT that
// mark, so the inclusive re-read of the boundary second cannot recount.
type Watch struct {
	Gen      int
	ScopeKey string
	Targets  []WatchTarget
	Cursors  map[string]time.Time
	seen     map[string]map[string]bool
	NewCount int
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
// keep cursors and badge); a different scope resets everything. Cursors
// seed to now: the watch badges new activity, it does not back-fill history.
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
	now := w.now()
	for _, t := range targets {
		w.Cursors[t.RegionScopeID] = now
	}
	if len(targets) == 0 {
		return nil
	}
	return WatchTick(w.Gen, w.delay())
}

// StopWatch tears the watch down (scope cleared/deleted): generation bump
// strands in-flight polls and pending ticks; the badge clears.
func (c *Component) StopWatch() {
	w := &c.Watch
	w.Gen++
	w.ScopeKey = ""
	w.Targets = nil
	w.Cursors = nil
	w.seen = nil
	w.NewCount = 0
}

// WatchTick schedules the next poll cycle.
func WatchTick(gen int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return WatchTickMsg{Gen: gen}
	})
}

// HandleWatchTick fans one LookupEvents poll out per member region — window
// [region cursor, now] — and re-arms the next cycle.
func (c *Component) HandleWatchTick(msg WatchTickMsg) tea.Cmd {
	w := &c.Watch
	if msg.Gen != w.Gen || len(w.Targets) == 0 {
		return nil
	}
	now := w.now()
	cmds := make([]tea.Cmd, 0, len(w.Targets)+1)
	for _, t := range w.Targets {
		cursor := w.Cursors[t.RegionScopeID]
		if !now.After(cursor) {
			continue
		}
		cmds = append(cmds, loadWatchEvents(t, w.Gen, w.ScopeKey, Window{Start: cursor, End: now}))
	}
	cmds = append(cmds, WatchTick(w.Gen, w.delay()))
	return tea.Batch(cmds...)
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

// ClearWatchBadge resets the badge count (the operator opened :changes).
func (c *Component) ClearWatchBadge() { c.Watch.NewCount = 0 }
