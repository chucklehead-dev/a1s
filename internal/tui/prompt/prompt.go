// Package prompt is a single-line command prompt with inline completion and
// per-session submit history. It owns the input field, completion cycling,
// and history recall, and reports typed Events (submit, cancel, change)
// instead of performing app effects. Callers own the command grammar, what
// submission means, and when an entry is recorded (RecordHistory). Contract:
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
	EventRecallHistory
)

// historyCap bounds the per-session submit history; the oldest entries are
// dropped first.
const historyCap = 50

// Event is a prompt-local intent. Callers map it to app-specific effects.
type Event struct {
	Kind EventKind
	Text string
}

// Completion is one candidate prompt completion.
type Completion struct {
	Value string
}

// Model owns one command prompt, an inline completion cursor, and a
// per-session submit history.
type Model struct {
	input       textinput.Model
	completions []Completion
	completion  int
	// history holds recorded submissions, oldest first. histActive marks an
	// in-progress up/down recall; histPos is the recalled index while active.
	history    []string
	histActive bool
	histPos    int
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
	m.histActive = false
	m.setInput(value)
}

// setInput replaces the input text without leaving history-recall mode; the
// exported SetValue is a caller reset and therefore does leave it.
func (m *Model) setInput(value string) {
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.clampCompletion()
}

// RecordHistory appends a submitted entry to the recall history. Blank
// entries and consecutive duplicates are dropped; the history is capped at
// historyCap entries, oldest first out.
func (m *Model) RecordHistory(entry string) {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return
	}
	if n := len(m.history); n > 0 && m.history[n-1] == entry {
		return
	}
	m.history = append(m.history, entry)
	if len(m.history) > historyCap {
		m.history = m.history[len(m.history)-historyCap:]
	}
}

// History returns the recorded submissions, oldest first.
func (m *Model) History() []string {
	return append([]string(nil), m.history...)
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
			m.histActive = false
			return Event{Kind: EventCancel, Text: m.Value()}, nil
		case "enter":
			m.histActive = false
			return Event{Kind: EventSubmit, Text: m.Value()}, nil
		case "tab":
			if c, ok := m.Completion(); ok {
				m.SetValue(c.Value)
				return Event{Kind: EventAcceptCompletion, Text: m.Value()}, nil
			}
			return Event{Kind: EventNone, Text: m.Value()}, nil
		case "up":
			if m.historyStep(-1) {
				return Event{Kind: EventRecallHistory, Text: m.Value()}, nil
			}
			m.cycle(-1)
			return Event{Kind: EventCycleCompletion, Text: m.Value()}, nil
		case "down":
			if m.historyStep(1) {
				return Event{Kind: EventRecallHistory, Text: m.Value()}, nil
			}
			m.cycle(1)
			return Event{Kind: EventCycleCompletion, Text: m.Value()}, nil
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.clampCompletion()
	// Any ordinary edit leaves history recall: the user took ownership of the
	// recalled text, so up/down return to completion cycling.
	m.histActive = false
	return Event{Kind: EventNone, Text: m.Value()}, cmd
}

// historyStep moves the history-recall cursor and reports whether the key was
// consumed as history navigation. Recall starts only from an EMPTY input on
// up (a non-empty input keeps completion cycling); once active it owns
// up/down until the user edits, submits, cancels, or steps past the newest
// entry back to an empty input.
func (m *Model) historyStep(delta int) bool {
	if len(m.history) == 0 {
		return false
	}
	if !m.histActive {
		if delta >= 0 || m.Value() != "" {
			return false
		}
		m.histActive = true
		m.histPos = len(m.history) - 1
		m.setInput(m.history[m.histPos])
		return true
	}
	pos := m.histPos + delta
	if pos < 0 {
		pos = 0
	}
	if pos >= len(m.history) {
		// Stepped past the newest entry: leave recall with an empty input.
		m.histActive = false
		m.setInput("")
		return true
	}
	m.histPos = pos
	m.setInput(m.history[pos])
	return true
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
