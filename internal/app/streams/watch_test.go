package streams

// Watch tests drive the poller with an injected clock and jitter — never
// wall-clock sleeps. Fan-out commands are executed synchronously against
// recording fake sources by unwrapping tea.BatchMsg.

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// recordingSource records the windows it was asked to fetch and returns a
// canned batch.
type recordingSource struct {
	windows []Window
	events  []StreamEvent
	err     error
}

func (r *recordingSource) CanFollow() bool { return false }
func (r *recordingSource) Fetch(_ context.Context, w Window, _ Cursor) ([]StreamEvent, Cursor, error) {
	r.windows = append(r.windows, w)
	return r.events, nil, r.err
}

// runCmds executes a command tree synchronously, collecting every message
// EXCEPT re-armed ticks (tea.Tick would sleep; ticks are asserted by count).
func runCmds(t *testing.T, cmd tea.Cmd) (msgs []tea.Msg, ticks int) {
	t.Helper()
	if cmd == nil {
		return nil, 0
	}
	// A tea.Tick command sleeps; detect it by NOT running leaf commands that
	// are not batch results — instead run everything and classify messages.
	// Watch fan-outs are plain funcs returning WatchEventsMsg immediately;
	// the re-arm is a tea.Tick we must not execute. tea.Batch wraps both, so
	// walk the batch and skip the tick by position: ticks are the only
	// command kind here that blocks, so run leaves with a guard timeout-free
	// approach — classify by message type after running only non-blocking
	// leaves is impossible generically, so the watch keeps the tick LAST in
	// its batch (see HandleWatchTick) and tests rely on that contract.
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for i, sub := range batch {
			if i == len(batch)-1 {
				ticks++ // the re-armed tick (kept last by contract)
				continue
			}
			subMsgs, subTicks := runCmds(t, sub)
			msgs = append(msgs, subMsgs...)
			ticks += subTicks
		}
		return msgs, ticks
	}
	return []tea.Msg{msg}, 0
}

func watchComponent(now *time.Time) Component {
	c := New(Options{})
	c.Watch.Clock = func() time.Time { return *now }
	c.Watch.Jitter = func() time.Duration { return WatchMinInterval }
	return c
}

func watchTargets(sources ...*recordingSource) []WatchTarget {
	regions := []string{"us-east-1", "us-west-2", "eu-west-1"}
	targets := make([]WatchTarget, 0, len(sources))
	for i, src := range sources {
		targets = append(targets, WatchTarget{
			RegionScopeID: "scope-" + regions[i],
			Region:        regions[i],
			Source:        src,
		})
	}
	return targets
}

func TestWatchStartSeedsCursorsAndArmsTick(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	src := &recordingSource{}
	cmd := c.StartWatch("groupContext:g1", watchTargets(src))
	if cmd == nil {
		t.Fatal("StartWatch did not arm the first tick")
	}
	if got := c.Watch.Cursors["scope-us-east-1"]; !got.Equal(now) {
		t.Fatalf("cursor seeded to %v, want now (%v) — the watch must not back-fill history", got, now)
	}
	if c.WatchBadge() != "" {
		t.Fatal("fresh watch raised a badge")
	}

	// Re-activating the SAME scope (a type switch) keeps state: no new tick.
	gen := c.Watch.Gen
	if cmd := c.StartWatch("groupContext:g1", watchTargets(src)); cmd != nil {
		t.Fatal("same-scope restart armed a duplicate tick chain")
	}
	if c.Watch.Gen != gen {
		t.Fatal("same-scope restart bumped the generation")
	}

	// A DIFFERENT scope resets generation and cursors.
	now = now.Add(time.Hour)
	if cmd := c.StartWatch("resourceContext:east", watchTargets(src)); cmd == nil {
		t.Fatal("new scope did not arm a tick")
	}
	if c.Watch.Gen == gen {
		t.Fatal("new scope kept the old generation")
	}
	if got := c.Watch.Cursors["scope-us-east-1"]; !got.Equal(now) {
		t.Fatalf("new scope cursor = %v, want re-seeded now", got)
	}
}

func TestWatchTickFansOutPerMemberRegion(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	east, west := &recordingSource{}, &recordingSource{}
	_ = c.StartWatch("groupContext:g1", watchTargets(east, west))
	start := now

	now = now.Add(90 * time.Second)
	msgs, ticks := runCmds(t, c.HandleWatchTick(WatchTickMsg{Gen: c.Watch.Gen}))
	if ticks != 1 {
		t.Fatalf("tick re-arm count = %d, want 1", ticks)
	}
	if len(msgs) != 2 {
		t.Fatalf("fan-out produced %d polls, want one per member region", len(msgs))
	}
	for _, src := range []*recordingSource{east, west} {
		if len(src.windows) != 1 {
			t.Fatalf("source polled %d times, want 1", len(src.windows))
		}
		w := src.windows[0]
		if !w.Start.Equal(start) || !w.End.Equal(now) {
			t.Fatalf("poll window = [%v, %v], want [cursor, now]", w.Start, w.End)
		}
	}
	for _, msg := range msgs {
		we, ok := msg.(WatchEventsMsg)
		if !ok {
			t.Fatalf("fan-out message %T, want WatchEventsMsg", msg)
		}
		if we.ScopeKey != "groupContext:g1" || we.Region == "" || we.RegionScopeID == "" {
			t.Fatalf("WatchEventsMsg missing row-matcher fields: %+v", we)
		}
	}

	// A stale tick (gen bumped by a scope switch) is fully ignored.
	c.StopWatch()
	if cmd := c.HandleWatchTick(WatchTickMsg{Gen: c.Watch.Gen - 1}); cmd != nil {
		t.Fatal("stale tick fanned out polls after StopWatch")
	}
}

func TestWatchEventsAdvanceCursorAndBadge(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	c := watchComponent(&now)
	src := &recordingSource{}
	_ = c.StartWatch("resourceContext:east", watchTargets(src))
	gen := c.Watch.Gen
	region := "scope-us-east-1"

	e1 := StreamEvent{ID: "e1", Timestamp: now.Add(30 * time.Second), Summary: "CreateBucket"}
	e2 := StreamEvent{ID: "e2", Timestamp: now.Add(70 * time.Second), Summary: "PutBucketPolicy"}
	// Newest first, as LookupEvents returns.
	c.HandleWatchEvents(WatchEventsMsg{Gen: gen, RegionScopeID: region, Events: []StreamEvent{e2, e1}})
	if got := c.Watch.NewCount; got != 2 {
		t.Fatalf("badge count = %d, want 2", got)
	}
	if got := c.Watch.Cursors[region]; !got.Equal(e2.Timestamp) {
		t.Fatalf("cursor = %v, want advanced to the newest event %v", got, e2.Timestamp)
	}
	if c.WatchBadge() != "● 2 changes" {
		t.Fatalf("badge = %q", c.WatchBadge())
	}

	// The next poll re-reads the boundary second inclusively: the same
	// newest event must not recount, a NEW event at the same second must.
	e3 := StreamEvent{ID: "e3", Timestamp: e2.Timestamp, Summary: "DeleteBucket"}
	c.HandleWatchEvents(WatchEventsMsg{Gen: gen, RegionScopeID: region, Events: []StreamEvent{e3, e2}})
	if got := c.Watch.NewCount; got != 3 {
		t.Fatalf("badge after boundary re-read = %d, want 3 (e2 deduped, e3 counted)", got)
	}

	// Errors are silent no-ops; stale generations are dropped.
	c.HandleWatchEvents(WatchEventsMsg{Gen: gen, RegionScopeID: region, Err: errFake("throttled")})
	c.HandleWatchEvents(WatchEventsMsg{Gen: gen - 1, RegionScopeID: region, Events: []StreamEvent{{ID: "x", Timestamp: now.Add(time.Hour)}}})
	if got := c.Watch.NewCount; got != 3 {
		t.Fatalf("badge after error/stale deliveries = %d, want unchanged 3", got)
	}

	// StopWatch clears the badge.
	c.StopWatch()
	if c.WatchBadge() != "" {
		t.Fatal("StopWatch kept the badge")
	}
	// ClearWatchBadge (the :changes path) clears without stopping.
	_ = c.StartWatch("resourceContext:east", watchTargets(src))
	c.HandleWatchEvents(WatchEventsMsg{Gen: c.Watch.Gen, RegionScopeID: region, Events: []StreamEvent{{ID: "y", Timestamp: now.Add(time.Second)}}})
	if c.WatchBadge() == "" {
		t.Fatal("setup: badge not raised")
	}
	c.ClearWatchBadge()
	if c.WatchBadge() != "" {
		t.Fatal("ClearWatchBadge kept the badge")
	}
	if len(c.Watch.Targets) == 0 {
		t.Fatal("ClearWatchBadge stopped the watch")
	}
}

func TestWatchSingleChangeBadgeGrammar(t *testing.T) {
	c := New(Options{})
	c.Watch.NewCount = 1
	if c.WatchBadge() != "● 1 change" {
		t.Fatalf("badge = %q", c.WatchBadge())
	}
}

type errFake string

func (e errFake) Error() string { return string(e) }
