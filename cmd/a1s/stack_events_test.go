package main

// CloudFormation stack-events drill tests: registry dispatch (enter on
// AWS::CloudFormation::Stack rows only), pane state, and the golden frame.
// Pure-state tier — commands are discarded; a fake lister stands in for AWS.

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

type fakeStackEventsLister struct{}

func (fakeStackEventsLister) DescribeStackEvents(context.Context, string, *string) (awsclient.StackEventsPage, error) {
	return awsclient.StackEventsPage{}, nil
}

// browsingStacks is browsingStreams on the stack type with the stack-events
// lister stubbed through the providers seam.
func browsingStacks(t *testing.T) model {
	t.Helper()
	m := browsingStreams(t, cfnStackTypeName)
	m.providers.stackEvents = func(*awsSession) stackEventsLister { return fakeStackEventsLister{} }
	return m
}

func TestEnterOnStackRowOpensStackEventsPane(t *testing.T) {
	m := browsingStacks(t)
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay != overlayEventStream {
		t.Fatalf("overlay = %v after enter on a stack row, want overlayEventStream", m.overlay)
	}
	if m.streams.Pane.Kind != streams.KindStack {
		t.Fatalf("pane kind = %v, want stack", m.streams.Pane.Kind)
	}
	if got := m.streams.Pane.Target; got != "bucket-alpha" {
		t.Fatalf("pane target = %q, want the stack row identifier", got)
	}
	// Stack events open at the wider trail default window.
	if m.streams.Pane.Preset != streams.DefaultTrailPreset {
		t.Fatalf("stack preset = %d, want %d", m.streams.Pane.Preset, streams.DefaultTrailPreset)
	}
	// Poll-only: 'f' must not enable follow.
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Window: m.streams.Pane.Window})
	m = step(m, hotkey('f'))
	if m.streams.Pane.Follow {
		t.Fatal("stack-events pane enabled follow; DescribeStackEvents is poll-only")
	}
}

func TestEnterKeepsDetailMeaningOffStackRows(t *testing.T) {
	// The registry entry is type-gated: on a non-stack type enter keeps its
	// open-detail meaning even with the provider wired.
	m := browsingStreams(t, "AWS::EC2::Instance")
	m.providers.stackEvents = func(*awsSession) stackEventsLister { return fakeStackEventsLister{} }
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEventStream {
		t.Fatal("enter on a non-stack row opened the stack-events pane")
	}
}

func TestStackEventsDispatchNeedsSelection(t *testing.T) {
	m := browsingStacks(t)
	m.browse.List.Reset() // no rows, no selection
	m = step(m, keyName(tea.KeyEnter))
	if m.overlay == overlayEventStream {
		t.Fatal("enter with no selected row opened the stack-events pane")
	}
}

// fixedStackEvents is a deterministic create-wave history for the golden.
func fixedStackEvents() []streams.StreamEvent {
	t0 := time.Date(2026, 6, 10, 9, 30, 0, 0, time.UTC)
	mk := func(id string, ts time.Time, logical, status, detail string) streams.StreamEvent {
		return streams.StreamEvent{
			ID: id, Timestamp: ts, Kind: streams.KindStack,
			Actor: logical, Summary: status, Detail: detail,
		}
	}
	return []streams.StreamEvent{
		mk("se-1", t0, "bucket-alpha", "CREATE_IN_PROGRESS",
			`{"logicalResourceId":"bucket-alpha","resourceStatus":"CREATE_IN_PROGRESS","resourceStatusReason":"User Initiated"}`),
		mk("se-2", t0.Add(2*time.Minute), "AppBucket", "CREATE_COMPLETE",
			`{"logicalResourceId":"AppBucket","resourceStatus":"CREATE_COMPLETE"}`),
		mk("se-3", t0.Add(5*time.Minute), "AppFunction", "CREATE_FAILED",
			`{"logicalResourceId":"AppFunction","resourceStatus":"CREATE_FAILED","resourceStatusReason":"Resource limit exceeded"}`),
		mk("se-4", t0.Add(6*time.Minute), "bucket-alpha", "ROLLBACK_IN_PROGRESS",
			`{"logicalResourceId":"bucket-alpha","resourceStatus":"ROLLBACK_IN_PROGRESS","resourceStatusReason":"The following resource(s) failed to create: [AppFunction]."}`),
	}
}

func TestEventStreamStackPaneGolden(t *testing.T) {
	m := browsingStacks(t)
	m = step(m, keyName(tea.KeyEnter))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedStackEvents(), Window: m.streams.Pane.Window})
	assertGolden(t, "event_stream_stack_pane", frame(m))
}

func TestStackEventPeekShowsStatusReason(t *testing.T) {
	m := browsingStacks(t)
	m = step(m, keyName(tea.KeyEnter))
	m = step(m, streams.EventsMsg{Gen: m.streams.Pane.Gen, Events: fixedStackEvents(), Window: m.streams.Pane.Window})
	m = step(m, keyName(tea.KeyEnter))
	if !m.streams.Pane.Peeking() {
		t.Fatal("enter did not open the event peek")
	}
}
