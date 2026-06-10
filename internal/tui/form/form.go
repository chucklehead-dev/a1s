// Package form is a reusable named text-input collection for small modal
// forms: ordered field specs, focus traversal, and value access by field
// name. It owns local interaction state only; callers own validation,
// submission semantics, and modal chrome. Contract: docs/components/form.md.
package form

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// FieldSpec describes one text input field.
type FieldSpec struct {
	Name        string
	Placeholder string
	Password    bool
}

// Model owns a small set of named text inputs and focus state. Callers own
// validation, submission, labels, and side effects.
type Model struct {
	fields []field
	focus  int
}

type field struct {
	name  string
	input textinput.Model
}

// New builds a form from specs. The first field is focused.
func New(specs []FieldSpec) Model {
	fields := make([]field, 0, len(specs))
	for i, spec := range specs {
		input := textinput.New()
		input.Placeholder = spec.Placeholder
		if spec.Password {
			input.EchoMode = textinput.EchoPassword
		}
		if i == 0 {
			input.Focus()
		}
		fields = append(fields, field{name: spec.Name, input: input})
	}
	return Model{fields: fields}
}

func (m *Model) Focus(name string) tea.Cmd {
	idx, ok := m.index(name)
	if !ok {
		return nil
	}
	m.Blur()
	m.focus = idx
	return m.fields[idx].input.Focus()
}

func (m *Model) FocusNext(delta int) tea.Cmd {
	if len(m.fields) == 0 {
		return nil
	}
	m.Blur()
	if m.focus < 0 || m.focus >= len(m.fields) {
		m.focus = 0
	} else {
		m.focus = (m.focus + delta) % len(m.fields)
		if m.focus < 0 {
			m.focus += len(m.fields)
		}
	}
	return m.fields[m.focus].input.Focus()
}

func (m *Model) Blur() {
	for i := range m.fields {
		m.fields[i].input.Blur()
	}
}

func (m *Model) AnyFocused() bool {
	for i := range m.fields {
		if m.fields[i].input.Focused() {
			return true
		}
	}
	return false
}

func (m *Model) Focused(name string) bool {
	idx, ok := m.index(name)
	return ok && m.fields[idx].input.Focused()
}

func (m *Model) SetWidth(width int) {
	for i := range m.fields {
		m.fields[i].input.SetWidth(width)
	}
}

func (m *Model) SetValue(name, value string) {
	idx, ok := m.index(name)
	if !ok {
		return
	}
	m.fields[idx].input.SetValue(value)
}

func (m *Model) Value(name string) string {
	idx, ok := m.index(name)
	if !ok {
		return ""
	}
	return m.fields[idx].input.Value()
}

func (m *Model) CursorEnd(name string) {
	idx, ok := m.index(name)
	if !ok {
		return
	}
	m.fields[idx].input.CursorEnd()
}

func (m *Model) InputView(name string) string {
	idx, ok := m.index(name)
	if !ok {
		return ""
	}
	return m.fields[idx].input.View()
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	if len(m.fields) == 0 || m.focus < 0 || m.focus >= len(m.fields) {
		return nil
	}
	var cmd tea.Cmd
	m.fields[m.focus].input, cmd = m.fields[m.focus].input.Update(msg)
	return cmd
}

func (m *Model) index(name string) (int, bool) {
	for i := range m.fields {
		if m.fields[i].name == name {
			return i, true
		}
	}
	return 0, false
}
