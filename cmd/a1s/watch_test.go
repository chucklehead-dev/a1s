package main

// Scope change watch tests (badge-only v1): activation arming, badge
// rendering in the activity slot, the :changes command, scope-switch and
// teardown resets. Pure-state tier — watch polls are commands that get
// discarded; results are injected as messages.

import (
	"strings"
	"testing"
	"time"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// watchingModel is browsing(t) with the scope watch armed for the active
// region scope and stream listers stubbed.
func watchingModel(t *testing.T) model {
	t.Helper()
	m := browsingStreams(t, "AWS::EC2::Instance")
	if cmd := m.startScopeWatch(); cmd == nil {
		t.Fatal("startScopeWatch did not arm the watch for an active region scope")
	}
	return m
}

func watchEvents(m *model, n int) streams.WatchEventsMsg {
	events := make([]streams.StreamEvent, 0, n)
	base := time.Now().UTC()
	for i := 0; i < n; i++ {
		events = append(events, streams.StreamEvent{
			ID:        "we-" + string(rune('a'+i)),
			Timestamp: base.Add(time.Duration(i+1) * time.Second),
			Kind:      streams.KindTrail,
			Summary:   "PutSomething",
			Resources: []streams.EventResource{{Type: "AWS::EC2::Instance", Name: "bucket-alpha"}},
		})
	}
	return streams.WatchEventsMsg{
		Gen:           m.streams.Watch.Gen,
		ScopeKey:      m.streams.Watch.ScopeKey,
		RegionScopeID: "east",
		Region:        "us-east-1",
		Events:        events,
	}
}

func TestScopeWatchBadgeRendersInActivitySlot(t *testing.T) {
	m := watchingModel(t)
	if strings.Contains(frame(m), "changes") {
		t.Fatal("badge rendered before any events arrived")
	}
	m = step(m, watchEvents(&m, 3))
	if got := m.streams.Watch.NewCount; got != 3 {
		t.Fatalf("watch count = %d, want 3", got)
	}
	if !strings.Contains(frame(m), "● 3 changes") {
		t.Fatalf("activity slot does not show the badge:\n%s", frame(m))
	}
	// Loading text wins the slot over the badge.
	m.browse.List.Loading = true
	if strings.Contains(frame(m), "changes") {
		t.Fatal("badge displaced live loading text")
	}
}

func TestChangesCommandOpensScopeWidePaneAndClearsBadge(t *testing.T) {
	m := watchingModel(t)
	m = step(m, watchEvents(&m, 2))
	if m.streams.WatchBadge() == "" {
		t.Fatal("setup: badge not raised")
	}

	cmd := m.openScopeChanges()
	if cmd == nil {
		t.Fatal(":changes returned no command with an active scope")
	}
	if m.overlay != overlayEventStream {
		t.Fatalf("overlay = %v, want overlayEventStream", m.overlay)
	}
	if m.streams.Pane.Kind != streams.KindTrail {
		t.Fatalf("pane kind = %v, want trail (scope-wide history)", m.streams.Pane.Kind)
	}
	if got := m.streams.Pane.Target; got != "east" {
		t.Fatalf("pane target = %q, want the scope alias", got)
	}
	if m.streams.WatchBadge() != "" {
		t.Fatal(":changes did not clear the badge")
	}
	// Scope-wide mode: no resource filter on the source.
	if src, ok := m.streams.Pane.Source.(streams.TrailSource); !ok || src.ResourceName != "" {
		t.Fatalf("pane source = %#v, want scope-wide TrailSource", m.streams.Pane.Source)
	}
}

func TestChangesCommandIsRegisteredBuiltin(t *testing.T) {
	if _, ok := builtinCommandByAlias("changes"); !ok {
		t.Fatal("changes is not a registered built-in command")
	}
	m := watchingModel(t)
	if cmd := m.resourceType.runBuiltInCommand(&m, "changes"); cmd == nil {
		t.Fatal("palette dispatch of :changes returned no command")
	}
	if m.overlay != overlayEventStream {
		t.Fatal("palette dispatch did not open the pane")
	}
}

func TestChangesCommandNeedsActiveScope(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.openScopeChanges(); cmd != nil {
		t.Fatal(":changes opened a pane with no active scope")
	}
	if m.status == "" {
		t.Fatal("no status hint for :changes without a scope")
	}
}

func TestScopeWatchSwitchResetsCursorAndBadge(t *testing.T) {
	m := watchingModel(t)
	m = step(m, watchEvents(&m, 2))
	gen := m.streams.Watch.Gen

	// Activate a different region scope: the watch restarts fresh.
	m.activeRegionScope = contexts.NewRegionRuntime(
		config.RegionScope{ID: "west", Alias: "west", CredentialID: "sdk", Region: "us-west-2"},
		staticProvider("sdk-key"),
		contexts.CredentialIdentity{CredentialID: "sdk", AccountID: "111111111111"},
	)
	m.browseRegionScopeID = "west"
	if cmd := m.startScopeWatch(); cmd == nil {
		t.Fatal("scope switch did not re-arm the watch")
	}
	if m.streams.Watch.Gen == gen {
		t.Fatal("scope switch kept the old watch generation")
	}
	if m.streams.WatchBadge() != "" {
		t.Fatal("scope switch kept the old scope's badge")
	}
	// A poll result from the OLD scope's generation is dropped.
	stale := watchEvents(&m, 1)
	stale.Gen = gen
	m = step(m, stale)
	if m.streams.WatchBadge() != "" {
		t.Fatal("stale watch events badged the new scope")
	}

	// Re-activating the SAME scope (type switch) keeps the watch state.
	m = step(m, watchEvents(&m, 1))
	if cmd := m.startScopeWatch(); cmd != nil {
		t.Fatal("same-scope reactivation re-armed a duplicate tick chain")
	}
	if m.streams.WatchBadge() == "" {
		t.Fatal("same-scope reactivation cleared the badge")
	}
}

func TestScopeWatchStopsOnContextTeardown(t *testing.T) {
	m := watchingModel(t)
	m = step(m, watchEvents(&m, 2))
	m.clearActiveContextAfterDelete()
	if m.streams.WatchBadge() != "" {
		t.Fatal("teardown kept the badge")
	}
	if len(m.streams.Watch.Targets) != 0 {
		t.Fatal("teardown kept watch targets")
	}
}
