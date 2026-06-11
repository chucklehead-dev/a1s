package main

// Row-staleness marker tests: WatchEventsMsg dispatch marks matching rows,
// refresh clears them, stale-scope events are dropped, and a golden verifies
// the visible marker in the identifier cell.
//
// Pure-state tier: commands are discarded, AWS calls never fire.

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// watchingWithRows arms the scope watch and loads sample rows so marker tests
// can check the row-level state without rebuilding the setup from scratch.
func watchingWithRows(t *testing.T) model {
	t.Helper()
	m := browsingStreams(t, "AWS::EC2::Instance")
	m.browse.List.Reset()
	m = step(m, samplePageMsg(m))
	m.browse.List.Tbl.SetCursor(0)
	if cmd := m.startScopeWatch(); cmd == nil {
		t.Fatal("startScopeWatch did not arm the watch")
	}
	return m
}

// watchEventsForRows builds a WatchEventsMsg with events referencing the given
// row identifiers under the EC2::Instance type.
func watchEventsForRows(m *model, ids ...string) streams.WatchEventsMsg {
	events := make([]streams.StreamEvent, 0, len(ids))
	base := time.Now().UTC()
	for i, id := range ids {
		events = append(events, streams.StreamEvent{
			ID:        "we-" + id,
			Timestamp: base.Add(time.Duration(i+1) * time.Second),
			Kind:      streams.KindTrail,
			Summary:   "ModifySomething",
			Resources: []streams.EventResource{{Type: "AWS::EC2::Instance", Name: id}},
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

// ---- marker set -------------------------------------------------------------

func TestStaleMarkerSetOnMatchingWatchEvents(t *testing.T) {
	m := watchingWithRows(t)
	msg := watchEventsForRows(&m, "bucket-alpha")
	m = step(m, msg)

	if m.browse.List.StaleCount() != 1 {
		t.Fatalf("stale count = %d, want 1", m.browse.List.StaleCount())
	}
	if !m.browse.List.StaleIDs["bucket-alpha"] {
		t.Fatal("bucket-alpha not in stale set")
	}
	if m.browse.List.StaleIDs["bucket-beta"] {
		t.Fatal("bucket-beta incorrectly marked stale")
	}
}

func TestStaleMarkerAppearsInIdentifierCell(t *testing.T) {
	m := watchingWithRows(t)
	m = step(m, watchEventsForRows(&m, "bucket-alpha"))

	got := frame(m)
	if !strings.Contains(got, "bucket-alpha ·") {
		t.Fatalf("staleness marker not visible in frame:\n%s", got)
	}
	// Unmarked rows must not carry the marker.
	if strings.Contains(got, "bucket-beta ·") || strings.Contains(got, "bucket-gamma ·") {
		t.Fatalf("unmarked rows carry the staleness marker:\n%s", got)
	}
}

func TestStaleStatusLineShowsRowCount(t *testing.T) {
	m := watchingWithRows(t)
	m = step(m, watchEventsForRows(&m, "bucket-alpha", "bucket-beta"))

	got := frame(m)
	if !strings.Contains(got, "2 rows changed upstream") {
		t.Fatalf("status line does not note stale count:\n%s", got)
	}
}

// ---- ARN-tail match ---------------------------------------------------------

func TestStaleMarkerARNTailMatch(t *testing.T) {
	// Event carries the full ARN; the row identifier is the bare name.
	m := watchingWithRows(t)
	arnEvents := streams.WatchEventsMsg{
		Gen:           m.streams.Watch.Gen,
		ScopeKey:      m.streams.Watch.ScopeKey,
		RegionScopeID: "east",
		Region:        "us-east-1",
		Events: []streams.StreamEvent{{
			ID:        "arn-event",
			Timestamp: time.Now().UTC(),
			Kind:      streams.KindTrail,
			Summary:   "PutObject",
			Resources: []streams.EventResource{
				{Type: "AWS::EC2::Instance", Name: "arn:aws:ec2:us-east-1:123456789012:instance/bucket-alpha"},
			},
		}},
	}
	m = step(m, arnEvents)

	if !m.browse.List.StaleIDs["bucket-alpha"] {
		t.Fatal("ARN-tail match: bucket-alpha not marked stale")
	}
}

// ---- cross-type events ignored ----------------------------------------------

func TestStaleMarkerCrossTypeEventsIgnored(t *testing.T) {
	m := watchingWithRows(t)
	crossType := streams.WatchEventsMsg{
		Gen:           m.streams.Watch.Gen,
		ScopeKey:      m.streams.Watch.ScopeKey,
		RegionScopeID: "east",
		Region:        "us-east-1",
		Events: []streams.StreamEvent{{
			ID:        "cross",
			Timestamp: time.Now().UTC(),
			Kind:      streams.KindTrail,
			Summary:   "PutBucketPolicy",
			Resources: []streams.EventResource{
				{Type: "AWS::S3::Bucket", Name: "bucket-alpha"},
			},
		}},
	}
	m = step(m, crossType)

	if m.browse.List.StaleCount() != 0 {
		t.Fatalf("cross-type event marked %d rows, want 0", m.browse.List.StaleCount())
	}
}

// ---- stale-scope guard (watch scope key mismatch) ---------------------------

func TestStaleMarkerDroppedForDifferentScope(t *testing.T) {
	m := watchingWithRows(t)

	// Build an event whose ScopeKey differs from the current browse scope key.
	differentScope := streams.WatchEventsMsg{
		Gen:           m.streams.Watch.Gen,
		ScopeKey:      "resourceContext:west", // not the active scope
		RegionScopeID: "west",
		Region:        "us-west-2",
		Events: []streams.StreamEvent{{
			ID:        "west-event",
			Timestamp: time.Now().UTC(),
			Kind:      streams.KindTrail,
			Summary:   "PutObject",
			Resources: []streams.EventResource{{Type: "AWS::EC2::Instance", Name: "bucket-alpha"}},
		}},
	}
	// Inject the different-scope ScopeKey straight into the message; it
	// bypasses HandleWatchEvents' gen guard (gen still matches) but the
	// handleWatchEventsMarker scope guard must catch it.
	m = step(m, differentScope)

	if m.browse.List.StaleCount() != 0 {
		t.Fatalf("wrong-scope WatchEventsMsg marked %d rows, want 0", m.browse.List.StaleCount())
	}
}

// ---- refresh clears markers -------------------------------------------------

func TestStaleMarkersCleared_OnRefresh(t *testing.T) {
	m := watchingWithRows(t)
	m = step(m, watchEventsForRows(&m, "bucket-alpha"))
	if m.browse.List.StaleCount() == 0 {
		t.Fatal("setup: no markers set before refresh")
	}

	// Simulate ctrl+r: the key reaches UpdateList which calls h.Reload().
	// In the pure-state tier, Reload() is discarded (the page never lands)
	// but the state mutation (Reset()) happens synchronously.
	m = step(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})

	if m.browse.List.StaleCount() != 0 {
		t.Fatalf("refresh kept %d stale markers, want 0", m.browse.List.StaleCount())
	}
}

// ---- scope/type switch clears markers ---------------------------------------

func TestStaleMarkersCleared_OnScopeSwitch(t *testing.T) {
	// After a scope switch, events carrying the OLD scope key must not add new
	// markers to the list. Existing markers from the old scope are cleared when
	// startResourceList resets the list on the next type selection; here we verify
	// only that new events from a stale scope are dropped by the scope guard.
	m := watchingWithRows(t)
	m = step(m, watchEventsForRows(&m, "bucket-alpha"))
	if m.browse.List.StaleCount() == 0 {
		t.Fatal("setup: no markers set before switch")
	}

	// Switch to a new region scope (re-arms the watch with a new scope key).
	m.activeRegionScope = contexts.NewRegionRuntime(
		config.RegionScope{ID: "west", Alias: "west", CredentialID: "sdk", Region: "us-west-2"},
		staticProvider("sdk-key"),
		contexts.CredentialIdentity{CredentialID: "sdk", AccountID: "111111111111"},
	)
	m.browseRegionScopeID = "west"
	_ = m.startScopeWatch()

	// Now send an event for the NEW scope pointing at "bucket-beta" which is
	// in the list. It should NOT be marked because the watch scope key is now
	// "resourceContext:west" but the WatchEventsMsg we craft carries the OLD key.
	oldScopeEvent := streams.WatchEventsMsg{
		Gen:           m.streams.Watch.Gen,    // matches new gen
		ScopeKey:      "resourceContext:east", // old scope key — must be dropped
		RegionScopeID: "east",
		Region:        "us-east-1",
		Events: []streams.StreamEvent{{
			ID:        "old",
			Timestamp: time.Now().UTC(),
			Kind:      streams.KindTrail,
			Resources: []streams.EventResource{{Type: "AWS::EC2::Instance", Name: "bucket-beta"}},
		}},
	}
	countBefore := m.browse.List.StaleCount()
	m = step(m, oldScopeEvent)

	// The stale count must not have INCREASED (old-scope event is dropped).
	if m.browse.List.StaleCount() > countBefore {
		t.Fatalf("old-scope WatchEventsMsg added %d new markers (count before=%d after=%d)",
			m.browse.List.StaleCount()-countBefore, countBefore, m.browse.List.StaleCount())
	}
}

// ---- golden: stale row visible in frame ------------------------------------

func TestStaleMarkerGolden(t *testing.T) {
	m := watchingWithRows(t)
	m = step(m, watchEventsForRows(&m, "bucket-alpha"))
	assertGolden(t, "list/stale_row", frame(m))
}

// ---- browse package unit tests: MarkStale / ClearStale ---------------------

func TestBrowseListMarkStale_MarkAndClear(t *testing.T) {
	m := browsingWithRows(t)
	ls := &m.browse.List

	if ls.StaleCount() != 0 {
		t.Fatal("fresh list has stale markers")
	}

	ls.MarkStale(&m, []string{"bucket-alpha", "bucket-beta"})
	if got := ls.StaleCount(); got != 2 {
		t.Fatalf("after MarkStale: count = %d, want 2", got)
	}

	// MarkStale again on a subset: accumulates.
	ls.MarkStale(&m, []string{"bucket-gamma"})
	if got := ls.StaleCount(); got != 3 {
		t.Fatalf("after second MarkStale: count = %d, want 3", got)
	}

	ls.ClearStale(&m)
	if got := ls.StaleCount(); got != 0 {
		t.Fatalf("after ClearStale: count = %d, want 0", got)
	}
}

func TestBrowseListMarkStale_EmptyIsNoOp(t *testing.T) {
	m := browsingWithRows(t)
	ls := &m.browse.List

	ls.MarkStale(&m, nil)
	ls.MarkStale(&m, []string{})
	if ls.StaleCount() != 0 {
		t.Fatalf("empty MarkStale set stale count to %d", ls.StaleCount())
	}
}

func TestBrowseListReset_ClearsStaleIDs(t *testing.T) {
	m := browsingWithRows(t)
	ls := &m.browse.List
	ls.MarkStale(&m, []string{"bucket-alpha"})
	if ls.StaleCount() == 0 {
		t.Fatal("setup: MarkStale had no effect")
	}

	ls.Reset()
	if ls.StaleCount() != 0 {
		t.Fatalf("Reset kept %d stale markers", ls.StaleCount())
	}
}

func TestBrowseListRestore_ClearsStaleIDs(t *testing.T) {
	m := browsingWithRows(t)
	ls := &m.browse.List
	ls.MarkStale(&m, []string{"bucket-alpha"})

	// Simulate a cache restore: build an entry and Restore it.
	entry := &browse.ListCacheEntry{
		IDs:       []string{"fresh-a"},
		ListProps: []string{`{"BucketName":"fresh-a"}`},
	}
	_ = ls.Restore(&m, entry)
	if ls.StaleCount() != 0 {
		t.Fatalf("Restore kept %d stale markers from the previous visit", ls.StaleCount())
	}
}
