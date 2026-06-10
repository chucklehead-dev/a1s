package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type errorModalField struct {
	Label string
	Value string
}

type errorModalScreen struct {
	title         string
	fields        []errorModalField
	reason        string
	width, height int
}

func newErrorModalScreen() errorModalScreen {
	return errorModalScreen{}
}

func (s *errorModalScreen) open(title string, fields []errorModalField, reason string) {
	s.title = strings.TrimSpace(title)
	s.fields = append(s.fields[:0], fields...)
	s.reason = strings.TrimSpace(reason)
}

func (s *errorModalScreen) setSize(w, h int) { s.width, s.height = w, h }

func (s *errorModalScreen) update(m *model, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "esc", "enter":
		return m.goBack()
	}
	return nil
}

func (s *errorModalScreen) view(m *model) string {
	title := s.title
	if title == "" {
		title = "Error"
	}
	lines := []string{"", errStyle.Render(title), ""}
	for _, field := range s.fields {
		label := strings.TrimSpace(field.Label)
		value := strings.TrimSpace(field.Value)
		if label == "" || value == "" {
			continue
		}
		lines = append(lines, dimStyle.Render(label+":")+" "+value)
	}
	if len(lines) > 2 {
		lines = append(lines, "")
	}
	if s.reason != "" {
		lines = append(lines, dimStyle.Render("reason:"))
		lines = append(lines, wrapModalText(s.reason, s.width)...)
		lines = append(lines, "")
	}
	lines = append(lines, dimStyle.Render("esc/enter close"))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func wrapModalText(text string, width int) []string {
	contentWidth := modalContentWidth(width)
	if contentWidth < 20 {
		contentWidth = 20
	}
	wrapped := lipgloss.NewStyle().Width(contentWidth).Render(text)
	return strings.Split(wrapped, "\n")
}

func (s *errorModalScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Back, m.browse.Session.Keys.Select}
}

func (m *model) showErrorModal(title string, err error, fields ...errorModalField) {
	if err == nil {
		return
	}
	m.status = ""
	m.spinnerActive = false
	m.overlay = overlayError
	m.errorModal.open(title, fields, awserror.Format(err))
	m.propagateSize()
}

func (m *model) resourceErrorFields(operation, typeName string, scope browseScope, extra ...errorModalField) []errorModalField {
	fields := make([]errorModalField, 0, 5+len(extra))
	if operation != "" {
		fields = append(fields, errorModalField{Label: "operation", Value: operation})
	}
	if typeName == "" && m != nil && m.aws != nil {
		typeName = m.aws.typeName
	}
	if typeName != "" {
		fields = append(fields, errorModalField{Label: "type", Value: typeName})
	}
	if m != nil {
		scope = scope.WithFallback(m.browseScope())
		origin := m.originForScope(scope)
		if origin.Context != "" {
			fields = append(fields, errorModalField{Label: "scope", Value: origin.Context})
		} else if key := scope.CacheKey(); key != "" {
			fields = append(fields, errorModalField{Label: "scope", Value: key})
		}
		if origin.Identity != "" {
			fields = append(fields, errorModalField{Label: "identity", Value: origin.Identity})
		}
		if origin.Region != "" {
			fields = append(fields, errorModalField{Label: "region", Value: origin.Region})
		}
	}
	fields = append(fields, extra...)
	return fields
}
