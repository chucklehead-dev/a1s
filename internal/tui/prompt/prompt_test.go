package prompt

import (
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
