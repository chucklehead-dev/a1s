package main

// Event-stream pane tests: hotkey gating, overlay routing, pane state
// transitions, stale-result drops, and golden frames. Pure-state tier —
// commands are discarded; fake sources stand in for AWS.

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeStreamSource is a canned Source for pane state tests.
type fakeStreamSource struct {
	follow bool
}

func (f fakeStreamSource) CanFollow() bool { return f.follow }
func (f fakeStreamSource) Fetch(context.Context, streams.Window, streams.Cursor) ([]streams.StreamEvent, streams.Cursor, error) {
	return nil, nil, nil
}

// fakeLogLister / fakeTrailLister satisfy the providers seam so opening the
// pane never builds AWS clients (the open path resolves a lister even though
// pure-state tests discard the load command).
type fakeLogLister struct{}

func (fakeLogLister) FilterLogEvents(context.Context, string, time.Time, time.Time, string, *string, int) (awsclient.LogEventsPage, error) {
	return awsclient.LogEventsPage{}, nil
}

type fakeTrailLister struct{}

func (fakeTrailLister) LookupEvents(context.Context, awsclient.TrailLookup) (awsclient.TrailEventsPage, error) {
	return awsclient.TrailEventsPage{}, nil
}

// browsingStreams is browsingWithRows with stream listers stubbed and the
// cursor on the first sample row.
func browsingStreams(t *testing.T, typeName string) model {
	t.Helper()
	m := browsingWithRows(t)
	m.aws.typeName = typeName
	m.providers.logEvents = func(*awsSession) logEventsLister { return fakeLogLister{} }
	m.providers.trail = func(*awsSession) trailEventsLister { return fakeTrailLister{} }
	// No live tail by default: follow exercises the documented poll path.
	m.providers.liveTail = func(*awsSession) liveTailStarter { return nil }
	return m
}

func fixedStreamEvents() []streams.StreamEvent {
	t0 := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	return []streams.StreamEvent{
		{ID: "e1", Timestamp: t0, Kind: streams.KindLogs, Summary: "service started", Detail: "service started"},
		{ID: "e2", Timestamp: t0.Add(time.Minute), Kind: streams.KindLogs, Summary: "request handled", Detail: `{"level":"info","msg":"request handled"}`},
	}
}

func TestLogsHotkeyGatedByResourceType(t *testing.T) {
	// Non-log-capable type: `l` must fall through to the list (column pan),
	// never open the pane.
	m := browsingStreams(t, "AWS::EC2::Instance")
	m = step(m, hotkey('l'))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after 'l' on EC2 instance, want none (key falls through to pan)", m.overlay)
	}

	// Log-group rows open their own group.
	m = browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	if m.overlay != overlayEventStream {
		t.Fatalf("overlay = %v after 'l' on log group, want overlayEventStream", m.overlay)
	}
	if m.streams.Pane.Kind != streams.KindLogs {
		t.Fatalf("pane kind = %v, want logs", m.streams.Pane.Kind)
	}
	if got := m.streams.Pane.Target; got != "bucket-alpha" {
		t.Fatalf("pane target = %q, want the row identifier as log group", got)
	}

	// Lambda functions derive /aws/lambda/<name>.
	m = browsingStreams(t, "AWS::Lambda::Function")
	m = step(m, hotkey('l'))
	if got := m.streams.Pane.Target; got != "/aws/lambda/bucket-alpha" {
		t.Fatalf("pane target = %q, want derived lambda log group", got)
	}
}

func TestHistoryHotkeyOpensTrailPaneForAnyType(t *testing.T) {
	m := browsingStreams(t, "AWS::EC2::Instance")
	m = step(m, keyPress('H', "H"))
	if m.overlay != overlayEventStream {
		t.Fatalf("overlay = %v after 'H', want overlayEventStream", m.overlay)
	}
	if m.streams.Pane.Kind != streams.KindTrail {
		t.Fatalf("pane kind = %v, want trail", m.streams.Pane.Kind)
	}
	if got := m.streams.Pane.Target; got != "bucket-alpha" {
		t.Fatalf("pane target = %q, want the row identifier", got)
	}
	// Trail panes open at the wider default window.
	if m.streams.Pane.Preset != streams.DefaultTrailPreset {
		t.Fatalf("trail preset = %d, want %d", m.streams.Pane.Preset, streams.DefaultTrailPreset)
	}
}

func TestHistoryHotkeyNoRowNoPane(t *testing.T) {
	m := browsingStreams(t, "AWS::EC2::Instance")
	m.browse.List.Reset() // drop the rows; no selection target
	m = step(m, keyPress('H', "H"))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after 'H' with no rows, want none", m.overlay)
	}
}

func TestEventStreamEscClosesAndStrandsInFlight(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	gen := m.streams.Pane.Gen
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v after esc, want none", m.overlay)
	}
	if m.streams.Pane.Gen == gen {
		t.Fatal("close must bump the pane generation to strand in-flight loads")
	}
	// A late result from the closed pane's generation is dropped.
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents()})
	if len(m.streams.Pane.Events) != 0 {
		t.Fatal("stale EventsMsg after close mutated pane state")
	}
}

func TestEventStreamStaleResultsDropped(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	gen := m.streams.Pane.Gen

	// A result from a superseded generation is dropped.
	m = step(m, streams.EventsMsg{Gen: gen - 1, Events: fixedStreamEvents()})
	if len(m.streams.Pane.Events) != 0 {
		t.Fatalf("stale-gen events applied: %d rows", len(m.streams.Pane.Events))
	}
	// The live generation applies and finishes the load.
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	if got := len(m.streams.Pane.Events); got != 2 {
		t.Fatalf("live events = %d rows, want 2", got)
	}
	if m.streams.Pane.Loading {
		t.Fatal("pane still loading after the window's final page")
	}
	// A duplicate delivery merges idempotently.
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	if got := len(m.streams.Pane.Events); got != 2 {
		t.Fatalf("re-delivered events doubled rows: %d", got)
	}
}

func TestEventStreamCursorChainsWithinWindow(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	gen := m.streams.Pane.Gen
	token := "page-2"
	cmd := m.streams.HandleEvents(&m, streams.EventsMsg{
		Gen:    gen,
		Events: fixedStreamEvents()[:1],
		Cursor: streams.Cursor(&token),
		Window: m.streams.Pane.Window,
	})
	if cmd == nil {
		t.Fatal("a page with a continuation cursor must chain the next load")
	}
	if !m.streams.Pane.Loading {
		t.Fatal("pane must stay loading while the window has more pages")
	}
}

func TestEventStreamErrorRendersInPane(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Err: errStub("filter log events: access denied")})
	if m.streams.Pane.Err == "" {
		t.Fatal("fetch error not surfaced on the pane")
	}
	if m.streams.Pane.Loading {
		t.Fatal("pane still loading after an error")
	}
}

func TestEventStreamFollowToggleOnlyForFollowableSources(t *testing.T) {
	// Trail pane: 'f' is a no-op (poll-only source).
	m := browsingStreams(t, "AWS::EC2::Instance")
	m = step(m, keyPress('H', "H"))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Window: m.streams.Pane.Window})
	m = step(m, hotkey('f'))
	if m.streams.Pane.Follow {
		t.Fatal("trail pane enabled follow; LookupEvents is poll-only")
	}

	// Logs pane: 'f' toggles.
	m = browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Window: m.streams.Pane.Window})
	m = step(m, hotkey('f'))
	if !m.streams.Pane.Follow {
		t.Fatal("logs pane did not enable follow")
	}
	m = step(m, hotkey('f'))
	if m.streams.Pane.Follow {
		t.Fatal("second 'f' did not disable follow")
	}
}

func TestEventStreamFollowPollsForwardWithBackoff(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	gen := m.streams.Pane.Gen
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	clock := base
	m.streams.Pane.Clock = func() time.Time { return clock }
	m.streams.Pane.Window = streams.Window{Start: base.Add(-time.Hour), End: base}
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	m = step(m, hotkey('f'))
	if !m.streams.Pane.Follow {
		t.Fatal("follow not enabled")
	}

	// The injected clock advances; the tick polls the forward window only.
	clock = base.Add(10 * time.Second)
	cmd := m.streams.HandleFollowTick(streams.FollowTickMsg{Gen: gen})
	if cmd == nil {
		t.Fatal("follow tick with an advanced clock must issue a poll")
	}
	if !m.streams.Pane.Loading {
		t.Fatal("forward poll must mark the pane loading")
	}

	// An empty forward result doubles the backoff delay…
	forward := streams.Window{Start: m.streams.Pane.Window.End, End: clock}
	m = step(m, streams.EventsMsg{Gen: gen, Window: forward, Follow: true})
	firstDelay := m.streams.Pane.FollowDelay
	if m.streams.Pane.Window.End != clock {
		t.Fatalf("window end = %v, want advanced to %v", m.streams.Pane.Window.End, clock)
	}
	m.streams.Pane.Loading = false
	clock = clock.Add(10 * time.Second)
	if cmd := m.streams.HandleFollowTick(streams.FollowTickMsg{Gen: gen}); cmd == nil {
		t.Fatal("second follow tick must poll")
	}
	m = step(m, streams.EventsMsg{Gen: gen, Window: streams.Window{Start: m.streams.Pane.Window.End, End: clock}, Follow: true})
	if m.streams.Pane.FollowDelay <= firstDelay {
		t.Fatalf("empty polls did not back off: %v -> %v", firstDelay, m.streams.Pane.FollowDelay)
	}

	// …and a stale tick (old generation) is ignored.
	if cmd := m.streams.HandleFollowTick(streams.FollowTickMsg{Gen: gen - 1}); cmd != nil {
		t.Fatal("stale follow tick issued a poll")
	}
}

func TestEventStreamPeekAndReturn(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})

	m = step(m, keyName(tea.KeyEnter))
	if !m.streams.Pane.Peeking() {
		t.Fatal("enter did not open the detail peek")
	}
	m = step(m, keyName(tea.KeyEscape))
	if m.streams.Pane.Peeking() {
		t.Fatal("esc did not step the peek back to the table")
	}
	if m.overlay != overlayEventStream {
		t.Fatal("esc from peek closed the pane instead of returning to the table")
	}
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatal("esc from the table did not close the pane")
	}
}

func TestEventStreamRangeKeysReload(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	preset := m.streams.Pane.Preset
	gen := m.streams.Pane.Gen
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})

	m = step(m, hotkey('['))
	if m.streams.Pane.Preset != preset+1 {
		t.Fatalf("preset after '[' = %d, want %d (wider)", m.streams.Pane.Preset, preset+1)
	}
	if m.streams.Pane.Gen == gen {
		t.Fatal("range change must reload under a new generation")
	}
	if len(m.streams.Pane.Events) != 0 {
		t.Fatal("range change must clear stale rows")
	}
	gen = m.streams.Pane.Gen
	m = step(m, hotkey(']'))
	if m.streams.Pane.Preset != preset {
		t.Fatalf("preset after ']' = %d, want %d (narrower)", m.streams.Pane.Preset, preset)
	}

	// Narrowing below the smallest preset is a clamped no-op (no reload).
	m.streams.Pane.Preset = 0
	gen = m.streams.Pane.Gen
	m = step(m, hotkey(']'))
	if m.streams.Pane.Gen != gen {
		t.Fatal("clamped range change must not reload")
	}
}

func TestEventStreamRefreshKeyReloads(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	gen := m.streams.Pane.Gen
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	m = step(m, hotkey('r'))
	if m.streams.Pane.Gen == gen {
		t.Fatal("'r' must refresh under a new generation")
	}
	if !m.streams.Pane.Loading || len(m.streams.Pane.Events) != 0 {
		t.Fatal("refresh must clear rows and reload")
	}
}

func TestEventStreamPaneGolden(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	assertGolden(t, "event_stream_logs_pane", frame(m))
}

func TestEventStreamTrailPaneGolden(t *testing.T) {
	m := browsingStreams(t, "AWS::EC2::Instance")
	m = step(m, keyPress('H', "H"))
	t0 := time.Date(2026, 6, 10, 9, 30, 0, 0, time.UTC)
	events := []streams.StreamEvent{
		{ID: "t1", Timestamp: t0, Kind: streams.KindTrail, Actor: "alice", Summary: "RunInstances",
			Detail: `{"eventName":"RunInstances"}`, Resources: []streams.EventResource{{Type: "AWS::EC2::Instance", Name: "bucket-alpha"}}},
		{ID: "t2", Timestamp: t0.Add(2 * time.Hour), Kind: streams.KindTrail, Actor: "deploy-bot", Summary: "TerminateInstances",
			Detail: `{"eventName":"TerminateInstances"}`},
	}
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: events, Window: m.streams.Pane.Window})
	assertGolden(t, "event_stream_trail_pane", frame(m))
}

func TestEventStreamPeekGolden(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	m = step(m, keyName(tea.KeyEnter))
	assertGolden(t, "event_stream_peek", frame(m))
}

// ---- live tail (StartLiveTail) path ----------------------------------------

type fakeTailSession struct {
	ch     chan awsclient.LiveTailBatch
	closed int
}

func (s *fakeTailSession) Events() <-chan awsclient.LiveTailBatch { return s.ch }
func (s *fakeTailSession) Close()                                 { s.closed++ }

type fakeTailStarter struct {
	session *fakeTailSession
	err     error
	calls   int
	pattern string
}

func (f *fakeTailStarter) StartLiveTail(_ context.Context, _, pattern string) (awsclient.LiveTailSession, error) {
	f.calls++
	f.pattern = pattern
	if f.err != nil {
		return nil, f.err
	}
	return f.session, nil
}

func browsingLiveTail(t *testing.T) (model, *fakeTailSession) {
	t.Helper()
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	session := &fakeTailSession{ch: make(chan awsclient.LiveTailBatch, 1)}
	starter := &fakeTailStarter{session: session}
	m.providers.liveTail = func(*awsSession) liveTailStarter { return starter }
	m = step(m, hotkey('l'))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})
	return m, session
}

func TestEventStreamLiveTailLifecycle(t *testing.T) {
	m, session := browsingLiveTail(t)
	gen := m.streams.Pane.Gen

	m = step(m, hotkey('f'))
	if !m.streams.Pane.Follow {
		t.Fatal("follow not enabled")
	}
	m = step(m, streams.TailStartedMsg{Gen: gen, Session: session})
	if m.streams.Pane.Tail == nil {
		t.Fatal("dialed tail session not installed")
	}

	// A live batch merges into the table and advances the window edge.
	tail := []streams.StreamEvent{{
		ID: "live-1", Timestamp: m.streams.Pane.Window.End.Add(time.Minute),
		Kind: streams.KindLogs, Summary: "live line", Detail: "live line",
	}}
	m = step(m, streams.TailEventsMsg{Gen: gen, Events: tail})
	if got := len(m.streams.Pane.Events); got != 3 {
		t.Fatalf("events after live batch = %d, want 3", got)
	}

	// Toggling follow off closes the session.
	m = step(m, hotkey('f'))
	if m.streams.Pane.Tail != nil || session.closed == 0 {
		t.Fatalf("follow-off left the tail session open (closed=%d)", session.closed)
	}
}

func TestEventStreamLiveTailDialFailureFallsBackToPoll(t *testing.T) {
	m, _ := browsingLiveTail(t)
	gen := m.streams.Pane.Gen
	m = step(m, hotkey('f'))
	m = step(m, streams.TailStartedMsg{Gen: gen, Err: errStub("subscription limit reached")})
	if m.streams.Pane.Tail != nil {
		t.Fatal("failed dial installed a session")
	}
	if !m.streams.Pane.Follow {
		t.Fatal("dial failure must keep follow on (poll fallback)")
	}
	if m.streams.Pane.FollowDelay != streams.FollowBaseDelay {
		t.Fatalf("poll fallback delay = %v, want base", m.streams.Pane.FollowDelay)
	}
	if m.status == "" {
		t.Fatal("poll fallback must leave a status note")
	}
}

func TestEventStreamCloseClosesTailSession(t *testing.T) {
	m, session := browsingLiveTail(t)
	gen := m.streams.Pane.Gen
	m = step(m, hotkey('f'))
	m = step(m, streams.TailStartedMsg{Gen: gen, Session: session})
	m = step(m, keyName(tea.KeyEscape))
	if m.overlay != overlayNone {
		t.Fatal("esc did not close the pane")
	}
	if session.closed == 0 {
		t.Fatal("closing the pane must close the live tail session")
	}
}

func TestEventStreamStaleTailSessionClosedOnArrival(t *testing.T) {
	m, session := browsingLiveTail(t)
	gen := m.streams.Pane.Gen
	m = step(m, hotkey('f'))
	// The pane refreshes (gen bump) before the dial lands.
	m = step(m, hotkey('r'))
	m = step(m, streams.TailStartedMsg{Gen: gen, Session: session})
	if m.streams.Pane.Tail != nil {
		t.Fatal("stale session installed")
	}
	if session.closed == 0 {
		t.Fatal("stale session must be closed on arrival, not leaked")
	}
}

// ---- server-side filter ------------------------------------------------------

func TestEventStreamFilterAppliesServerSidePattern(t *testing.T) {
	m := browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	gen := m.streams.Pane.Gen
	m = step(m, streams.EventsMsg{Gen: gen, Events: fixedStreamEvents(), Window: m.streams.Pane.Window})

	m = step(m, hotkey('/'))
	if !m.streams.Pane.FilterEntry {
		t.Fatal("'/' did not open the filter prompt")
	}
	if !m.textEntryFocused() {
		t.Fatal("filter entry must suppress global single-char hotkeys")
	}
	for _, r := range "error" {
		m = step(m, hotkey(r))
	}
	m = step(m, keyName(tea.KeyEnter))
	if m.streams.Pane.FilterEntry {
		t.Fatal("enter did not commit the filter")
	}
	if got := m.streams.Pane.Pattern; got != "error" {
		t.Fatalf("committed pattern = %q, want error", got)
	}
	if m.streams.Pane.Gen == gen {
		t.Fatal("committing a filter must reload server-side (new generation)")
	}
	src, ok := m.streams.Pane.Source.(streams.LogsSource)
	if !ok || src.Pattern != "error" {
		t.Fatalf("source not rebuilt with the pattern: %#v", m.streams.Pane.Source)
	}

	// Esc cancels entry without clobbering the committed pattern.
	m = step(m, hotkey('/'))
	m = step(m, keyName(tea.KeyEscape))
	if m.streams.Pane.FilterEntry {
		t.Fatal("esc did not cancel filter entry")
	}
	if m.streams.Pane.Pattern != "error" {
		t.Fatal("cancel clobbered the committed pattern")
	}
	if m.overlay != overlayEventStream {
		t.Fatal("esc in filter entry closed the pane")
	}
}

// ---- pane-local column picking (A2) ------------------------------------------

// trailWithEvents opens the history pane on a non-log type and seeds two trail
// events with rich CloudTrailEvent detail so the catalog columns have values.
func trailWithEvents(t *testing.T) model {
	t.Helper()
	m := browsingStreams(t, "AWS::EC2::Instance")
	m = step(m, keyPress('H', "H"))
	t0 := time.Date(2026, 6, 10, 9, 30, 0, 0, time.UTC)
	events := []streams.StreamEvent{
		{ID: "t1", Timestamp: t0, Kind: streams.KindTrail, Actor: "alice", Summary: "RunInstances",
			Detail:    `{"awsRegion":"us-east-1","errorCode":"","sourceIPAddress":"1.2.3.4"}`,
			Resources: []streams.EventResource{{Type: "AWS::EC2::Instance", Name: "i-abc"}}},
		{ID: "t2", Timestamp: t0.Add(time.Hour), Kind: streams.KindTrail, Actor: "deploy-bot", Summary: "TerminateInstances",
			Detail: `{"awsRegion":"us-west-2","errorCode":"Client.Error"}`},
	}
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: events, Window: m.streams.Pane.Window})
	return m
}

func TestEventStreamColumnPickerOpensOnlyForTrail(t *testing.T) {
	// Trail pane: 'c' opens the pane-local picker.
	m := trailWithEvents(t)
	if m.streams.Pane.PickingColumns() {
		t.Fatal("picker open before 'c'")
	}
	m = step(m, hotkey('c'))
	if !m.streams.Pane.PickingColumns() {
		t.Fatal("'c' did not open the column picker on the trail pane")
	}
	// Esc discards and returns to the table (does not close the pane).
	m = step(m, keyName(tea.KeyEscape))
	if m.streams.Pane.PickingColumns() {
		t.Fatal("esc did not close the picker")
	}
	if m.overlay != overlayEventStream {
		t.Fatal("esc from the picker closed the pane")
	}

	// Logs pane: 'c' is a no-op (logs stay two-column).
	m = browsingStreams(t, "AWS::Logs::LogGroup")
	m = step(m, hotkey('l'))
	m = step(m, hotkey('c'))
	if m.streams.Pane.PickingColumns() {
		t.Fatal("'c' opened a picker on the logs pane")
	}
}

func TestEventStreamColumnPickerApplyChangesColumns(t *testing.T) {
	m := trailWithEvents(t)
	before := len(m.streams.Pane.Tbl.Columns())
	m = step(m, hotkey('c'))
	// Move the cursor onto the first unselected catalog row (region, row 3)
	// and toggle it on, then apply.
	m.streams.Pane.Tbl.SetCursor(0) // table cursor is the picker's now
	for i := 0; i < 3; i++ {
		m = step(m, keyName(tea.KeyDown))
	}
	m = step(m, hotkey(' '))
	m = step(m, keyName(tea.KeyEnter))
	if m.streams.Pane.PickingColumns() {
		t.Fatal("enter did not close the picker")
	}
	ids := m.streams.Pane.Columns
	if len(ids) <= 3 {
		t.Fatalf("applied columns = %v, want a fourth column added", ids)
	}
	if got := len(m.streams.Pane.Tbl.Columns()); got <= before {
		t.Fatalf("table columns after apply = %d, want > %d", got, before)
	}
}

func TestEventStreamColumnSelectionResetsOnReopen(t *testing.T) {
	// Apply a non-default selection, close the pane, reopen: v1 persistence is
	// session-scoped per open, so the selection reseeds to the catalog default.
	m := trailWithEvents(t)
	m.streams.Pane.Columns = []string{"time", "event", "region"}
	m = step(m, keyName(tea.KeyEscape)) // close pane
	m = step(m, keyPress('H', "H"))     // reopen history
	if got := m.streams.Pane.Columns; len(got) != 3 || got[2] != "user" {
		t.Fatalf("reopened columns = %v, want the catalog default", got)
	}
}

func TestEventStreamFilterUnavailableForTrail(t *testing.T) {
	m := browsingStreams(t, "AWS::EC2::Instance")
	m = step(m, keyPress('H', "H"))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Window: m.streams.Pane.Window})
	m = step(m, hotkey('/'))
	if m.streams.Pane.FilterEntry {
		t.Fatal("trail pane opened a filter prompt; LookupEvents has no pattern filter")
	}
}
