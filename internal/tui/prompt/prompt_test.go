package prompt

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func key(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func TestCompletionCyclesWithoutChangingText(t *testing.T) {
	p := New()
	p.SetValue("res")
	p.SetCompletions([]Completion{{Value: "resources"}, {Value: "resourcecontext"}})

	event, _ := p.Update(key(tea.KeyDown))

	if event.Kind != EventCycleCompletion {
		t.Fatalf("event = %v, want cycle", event.Kind)
	}
	if got := p.Value(); got != "res" {
		t.Fatalf("value = %q, want unchanged res", got)
	}
	if got := p.CompletionIndex(); got != 1 {
		t.Fatalf("completion index = %d, want 1", got)
	}
	if got := p.Ghost(); got != "ourcecontext" {
		t.Fatalf("ghost = %q, want ourcecontext", got)
	}
}

func TestTabAcceptsCurrentCompletion(t *testing.T) {
	p := New()
	p.SetValue("res")
	p.SetCompletions([]Completion{{Value: "resources"}})

	event, _ := p.Update(key(tea.KeyTab))

	if event.Kind != EventAcceptCompletion {
		t.Fatalf("event = %v, want accept", event.Kind)
	}
	if got := p.Value(); got != "resources" {
		t.Fatalf("value = %q, want resources", got)
	}
	if got := p.Ghost(); got != "" {
		t.Fatalf("ghost after accept = %q, want empty", got)
	}
}

func TestEnterSubmitsPromptText(t *testing.T) {
	p := New()
	p.SetValue("AWS::S3::Bucket prod")

	event, _ := p.Update(key(tea.KeyEnter))

	if event.Kind != EventSubmit {
		t.Fatalf("event = %v, want submit", event.Kind)
	}
	if event.Text != "AWS::S3::Bucket prod" {
		t.Fatalf("event text = %q", event.Text)
	}
}

func TestEscapeCancels(t *testing.T) {
	p := New()
	p.SetValue("res")

	event, _ := p.Update(key(tea.KeyEscape))

	if event.Kind != EventCancel {
		t.Fatalf("event = %v, want cancel", event.Kind)
	}
}

func TestHistoryRecallOnEmptyInput(t *testing.T) {
	p := New()
	p.RecordHistory("one")
	p.RecordHistory("two")

	event, _ := p.Update(key(tea.KeyUp))
	if event.Kind != EventRecallHistory || p.Value() != "two" {
		t.Fatalf("first up = (%v, %q), want recall of two", event.Kind, p.Value())
	}

	event, _ = p.Update(key(tea.KeyUp))
	if event.Kind != EventRecallHistory || p.Value() != "one" {
		t.Fatalf("second up = (%v, %q), want recall of one", event.Kind, p.Value())
	}

	// Up at the oldest entry stays put instead of wrapping.
	event, _ = p.Update(key(tea.KeyUp))
	if event.Kind != EventRecallHistory || p.Value() != "one" {
		t.Fatalf("third up = (%v, %q), want clamped at one", event.Kind, p.Value())
	}

	event, _ = p.Update(key(tea.KeyDown))
	if event.Kind != EventRecallHistory || p.Value() != "two" {
		t.Fatalf("down = (%v, %q), want two", event.Kind, p.Value())
	}

	// Down past the newest entry leaves recall and clears the input.
	event, _ = p.Update(key(tea.KeyDown))
	if event.Kind != EventRecallHistory || p.Value() != "" {
		t.Fatalf("down past newest = (%v, %q), want empty exit", event.Kind, p.Value())
	}

	// Out of recall, down is completion cycling again.
	event, _ = p.Update(key(tea.KeyDown))
	if event.Kind != EventCycleCompletion {
		t.Fatalf("down after exit = %v, want cycle", event.Kind)
	}
}

func TestNonEmptyInputKeepsCompletionCycling(t *testing.T) {
	p := New()
	p.RecordHistory("credentials")
	p.SetValue("res")
	p.SetCompletions([]Completion{{Value: "resources"}, {Value: "resourcecontext"}})

	event, _ := p.Update(key(tea.KeyUp))

	if event.Kind != EventCycleCompletion {
		t.Fatalf("event = %v, want cycle (history must not fire on non-empty input)", event.Kind)
	}
	if got := p.Value(); got != "res" {
		t.Fatalf("value = %q, want unchanged res", got)
	}
}

func TestDownDoesNotStartHistoryRecall(t *testing.T) {
	p := New()
	p.RecordHistory("credentials")

	event, _ := p.Update(key(tea.KeyDown))

	if event.Kind != EventCycleCompletion || p.Value() != "" {
		t.Fatalf("down on empty input = (%v, %q), want completion cycle, empty value", event.Kind, p.Value())
	}
}

func TestTypingExitsHistoryRecall(t *testing.T) {
	p := New()
	p.RecordHistory("one")
	p.RecordHistory("two")

	p.Update(key(tea.KeyUp)) // recall "two"
	p.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})

	if got := p.Value(); got != "twox" {
		t.Fatalf("value = %q, want twox", got)
	}
	// Edited text is non-empty, so up returns to completion cycling.
	event, _ := p.Update(key(tea.KeyUp))
	if event.Kind != EventCycleCompletion || p.Value() != "twox" {
		t.Fatalf("up after edit = (%v, %q), want cycle with unchanged text", event.Kind, p.Value())
	}
}

func TestRecordHistoryDedupesConsecutiveAndSkipsBlank(t *testing.T) {
	p := New()
	p.RecordHistory("one")
	p.RecordHistory("one")
	p.RecordHistory("  ")
	p.RecordHistory("two")
	p.RecordHistory("one")

	got := p.History()
	want := []string{"one", "two", "one"}
	if len(got) != len(want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("history = %v, want %v", got, want)
		}
	}
}

func TestRecordHistoryCapsAtFifty(t *testing.T) {
	p := New()
	for i := 0; i < 60; i++ {
		p.RecordHistory(fmt.Sprintf("cmd-%d", i))
	}

	got := p.History()
	if len(got) != 50 {
		t.Fatalf("history length = %d, want 50", len(got))
	}
	if got[0] != "cmd-10" || got[len(got)-1] != "cmd-59" {
		t.Fatalf("history bounds = %q..%q, want cmd-10..cmd-59", got[0], got[len(got)-1])
	}
	// The newest entry survives; the oldest ten were dropped.
	event, _ := p.Update(key(tea.KeyUp))
	if event.Kind != EventRecallHistory || p.Value() != got[len(got)-1] {
		t.Fatalf("up = (%v, %q), want newest entry %q", event.Kind, p.Value(), got[len(got)-1])
	}
}

func TestSubmitLeavesHistoryRecall(t *testing.T) {
	p := New()
	p.RecordHistory("one")
	p.Update(key(tea.KeyUp)) // recall "one"

	event, _ := p.Update(key(tea.KeyEnter))
	if event.Kind != EventSubmit || event.Text != "one" {
		t.Fatalf("submit = (%v, %q), want submit of one", event.Kind, event.Text)
	}

	// Recall state did not survive the submit: with the value reset, up starts
	// from the newest entry again.
	p.SetValue("")
	event, _ = p.Update(key(tea.KeyUp))
	if event.Kind != EventRecallHistory || p.Value() != "one" {
		t.Fatalf("up after submit = (%v, %q), want fresh recall of one", event.Kind, p.Value())
	}
}
