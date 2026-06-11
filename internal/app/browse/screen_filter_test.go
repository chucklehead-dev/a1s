package browse

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func typeFilter(s *FilterScreen, text string) {
	for _, r := range text {
		s.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// TestFilterPromptHistoryRecall: a submitted filter is recorded and recalled
// with up on an EMPTY input, and the recall arms the debounce so the recalled
// query previews live, exactly like typing.
func TestFilterPromptHistoryRecall(t *testing.T) {
	s := NewFilterScreen()
	_ = s.Open("")
	typeFilter(&s, "beta")
	event, _ := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if event.Kind != FilterEventSubmit || event.Query != "beta" {
		t.Fatalf("submit = (%v, %q), want submit of beta", event.Kind, event.Query)
	}

	_ = s.Open("")
	event, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if event.Kind != FilterEventNone {
		t.Fatalf("recall event = %v, want none (recall is not a submit)", event.Kind)
	}
	if got := s.Value(); got != "beta" {
		t.Fatalf("recalled value = %q, want beta", got)
	}
	if cmd == nil {
		t.Fatal("recall should arm the debounce for a live preview")
	}
}

// A non-empty input (the overlay opens seeded with the committed filter)
// keeps up/down inert — history recall starts only from an empty input.
func TestFilterPromptHistoryRequiresEmptyInput(t *testing.T) {
	s := NewFilterScreen()
	_ = s.Open("")
	typeFilter(&s, "one")
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	_ = s.Open("seeded")
	event, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if event.Kind != FilterEventNone || cmd != nil {
		t.Fatalf("up on seeded input = (%v, cmd %v), want inert", event.Kind, cmd)
	}
	if got := s.Value(); got != "seeded" {
		t.Fatalf("value = %q, want unchanged seeded", got)
	}
}
