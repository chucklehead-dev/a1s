package main

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type deleteFailureDecision int

const (
	deleteFailureContinue deleteFailureDecision = iota
	deleteFailureRetry
	deleteFailureAbort
)

type deleteErrorScreen struct {
	ignoreFurtherErrors bool
	w, h                int
}

func newDeleteErrorScreen() deleteErrorScreen {
	return deleteErrorScreen{}
}

func (s *deleteErrorScreen) open(ignoreFurtherErrors bool) {
	s.ignoreFurtherErrors = ignoreFurtherErrors
}

func (s *deleteErrorScreen) setSize(w, h int) { s.w, s.h = w, h }

func (s *deleteErrorScreen) update(m *model, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "i", " ":
		s.ignoreFurtherErrors = !s.ignoreFurtherErrors
		return nil
	case "a", "esc":
		return m.resolveDeleteBatchFailure(deleteFailureAbort, s.ignoreFurtherErrors)
	case "r":
		return m.resolveDeleteBatchFailure(deleteFailureRetry, s.ignoreFurtherErrors)
	case "c", "enter":
		return m.resolveDeleteBatchFailure(deleteFailureContinue, s.ignoreFurtherErrors)
	}
	return nil
}

func (s *deleteErrorScreen) view(m *model) string {
	target := deleteTarget{}
	if idx := m.mutate.DeleteBatch.FailedIndex; idx >= 0 && idx < len(m.mutate.DeleteBatch.Targets) {
		target = m.mutate.DeleteBatch.Targets[idx]
	}
	check := "[ ]"
	if s.ignoreFurtherErrors {
		check = "[x]"
	}
	lines := []string{
		errStyle.Render("⚠ Delete failed"),
		"",
		dimStyle.Render("scope:   ") + target.ContextAlias,
		dimStyle.Render("region:  ") + target.Region,
		dimStyle.Render("id:      ") + target.Ref.Identifier,
		"",
		dimStyle.Render("reason:"),
		m.mutate.DeleteBatch.LastError,
		"",
		fmt.Sprintf("%s ignore further errors in this batch", check),
		"",
		dimStyle.Render("a abort · r retry · c/enter continue · i/space toggle"),
	}
	if s.w > 0 {
		for i, line := range lines {
			lines[i] = ansiTruncate(line, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *deleteErrorScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "abort")),
		key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "retry")),
		key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "continue")),
		key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "ignore")),
	}
}
