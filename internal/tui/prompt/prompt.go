// Package prompt is a single-line command prompt with inline completion. It
// owns the input field and completion cycling, and reports typed Events
// (submit, cancel, change) instead of performing app effects. Callers own the
// command grammar and what submission means. Contract:
// docs/components/prompt.md.
package prompt

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// EventKind identifies a prompt-local intent emitted by Update.
type EventKind int

const (
	EventNone EventKind = iota
	EventSubmit
	EventCancel
	EventAcceptCompletion
	EventCycleCompletion
)

// Event is a prompt-local intent. Callers map it to app-specific effects.
type Event struct {
	Kind EventKind
	Text string
}

// Completion is one candidate prompt completion.
type Completion struct {
	Value string
}

// Model owns one command prompt and an inline completion cursor.
type Model struct {
	input       textinput.Model
	completions []Completion
	completion  int
}

// New returns a focused prompt.
func New() Model {
	input := textinput.New()
	input.Prompt = ""
	input.Focus()
	return Model{input: input}
}

func (m *Model) SetWidth(width int) { m.input.SetWidth(width) }
func (m *Model) Focus() tea.Cmd     { return m.input.Focus() }
func (m *Model) Blur()              { m.input.Blur() }
func (m *Model) Focused() bool      { return m.input.Focused() }
func (m *Model) Value() string      { return m.input.Value() }
func (m *Model) SetValue(value string) {
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.clampCompletion()
}

// SetCompletions replaces the completion candidates and clamps the cursor.
func (m *Model) SetCompletions(completions []Completion) {
	m.completions = append(m.completions[:0], completions...)
	m.clampCompletion()
}

func (m *Model) Completions() []Completion {
	return append([]Completion(nil), m.completions...)
}

func (m *Model) CompletionIndex() int {
	if len(m.completions) == 0 {
		return -1
	}
	return m.completion
}

func (m *Model) Completion() (Completion, bool) {
	if len(m.completions) == 0 || m.completion < 0 || m.completion >= len(m.completions) {
		return Completion{}, false
	}
	return m.completions[m.completion], true
}

// Ghost returns the suffix of the current completion that is not yet typed.
func (m *Model) Ghost() string {
	c, ok := m.Completion()
	if !ok {
		return ""
	}
	value := c.Value
	text := m.Value()
	if strings.HasPrefix(value, text) {
		return value[len(text):]
	}
	if strings.HasPrefix(strings.ToLower(value), strings.ToLower(text)) {
		return value[len(text):]
	}
	return ""
}

func (m *Model) View() string { return m.input.View() }

func (m *Model) Update(msg tea.Msg) (Event, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc":
			return Event{Kind: EventCancel, Text: m.Value()}, nil
		case "enter":
			return Event{Kind: EventSubmit, Text: m.Value()}, nil
		case "tab":
			if c, ok := m.Completion(); ok {
				m.SetValue(c.Value)
				return Event{Kind: EventAcceptCompletion, Text: m.Value()}, nil
			}
			return Event{Kind: EventNone, Text: m.Value()}, nil
		case "up":
			m.cycle(-1)
			return Event{Kind: EventCycleCompletion, Text: m.Value()}, nil
		case "down":
			m.cycle(1)
			return Event{Kind: EventCycleCompletion, Text: m.Value()}, nil
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.clampCompletion()
	return Event{Kind: EventNone, Text: m.Value()}, cmd
}

func (m *Model) cycle(delta int) {
	if len(m.completions) == 0 {
		m.completion = 0
		return
	}
	m.completion = (m.completion + delta) % len(m.completions)
	if m.completion < 0 {
		m.completion += len(m.completions)
	}
}

func (m *Model) clampCompletion() {
	if len(m.completions) == 0 {
		m.completion = 0
		return
	}
	if m.completion < 0 {
		m.completion = 0
	}
	if m.completion >= len(m.completions) {
		m.completion = len(m.completions) - 1
	}
}
