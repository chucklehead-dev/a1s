package form

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestNamedFieldValueAndFocus(t *testing.T) {
	f := New([]FieldSpec{{Name: "path", Placeholder: "out.jsonl"}})

	f.SetValue("path", "a.jsonl")
	f.CursorEnd("path")
	if got := f.Value("path"); got != "a.jsonl" {
		t.Fatalf("value = %q, want a.jsonl", got)
	}
	if f.Focus("path") == nil {
		t.Fatal("focus should return a command")
	}
	if got := f.InputView("path"); got == "" {
		t.Fatal("input view should render")
	}
}

func TestUpdateMutatesFocusedInput(t *testing.T) {
	f := New([]FieldSpec{{Name: "path"}})

	if cmd := f.Update(tea.KeyPressMsg{Code: 'a', Text: "a"}); cmd != nil {
		_ = cmd()
	}
	if got := f.Value("path"); got != "a" {
		t.Fatalf("value = %q, want a", got)
	}
}

func TestFocusNextWrapsForwardAndBackward(t *testing.T) {
	f := New([]FieldSpec{{Name: "first"}, {Name: "second"}, {Name: "third"}})

	if !f.Focused("first") || !f.AnyFocused() {
		t.Fatal("first field should start focused")
	}
	if cmd := f.FocusNext(1); cmd == nil {
		t.Fatal("focus next should return a command")
	}
	if !f.Focused("second") {
		t.Fatal("second field should be focused after tab")
	}
	_ = f.FocusNext(-1)
	if !f.Focused("first") {
		t.Fatal("first field should be focused after shift-tab")
	}
	_ = f.FocusNext(-1)
	if !f.Focused("third") {
		t.Fatal("third field should be focused after backward wrap")
	}
}

func TestAnyFocusedTracksBlur(t *testing.T) {
	f := New([]FieldSpec{{Name: "path"}})

	if !f.AnyFocused() {
		t.Fatal("new form should have a focused field")
	}
	f.Blur()
	if f.AnyFocused() {
		t.Fatal("blurred form should not report focused fields")
	}
}

func TestUnknownFieldIsNoop(t *testing.T) {
	f := New([]FieldSpec{{Name: "path"}})

	f.SetValue("missing", "x")
	if got := f.Value("missing"); got != "" {
		t.Fatalf("missing value = %q, want empty", got)
	}
	if f.Focus("missing") != nil {
		t.Fatal("missing field focus should not return command")
	}
}
