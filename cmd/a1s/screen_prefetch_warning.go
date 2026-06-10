package main

import (
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type prefetchWarningScreen struct {
	dismissed bool
	threshold int
	count     int
	width     int
}

func newPrefetchWarningScreen() prefetchWarningScreen {
	return prefetchWarningScreen{}
}

func (s *prefetchWarningScreen) open(m *model) tea.Cmd {
	cfg := m.mutate.Session.BulkWarnings
	s.dismissed = cfg.DismissedDefault
	s.threshold = cfg.InitialThreshold
	s.count = len(m.browse.List.IDs)
	m.overlay = overlayPrefetchWarning
	m.status = ""
	m.propagateSize()
	return nil
}

func (s *prefetchWarningScreen) update(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			m.overlay = overlayNone
			return m.startPrefetchAll()
		case " ", "space":
			s.dismissed = !s.dismissed
			return nil
		case "esc":
			m.closeOverlay()
			m.status = "prefetch cancelled"
			return nil
		}
		if km.Key().Code == tea.KeySpace {
			s.dismissed = !s.dismissed
		}
	}
	return nil
}

func (s *prefetchWarningScreen) view(m *model) string {
	checked := " "
	if s.dismissed {
		checked = "x"
	}
	lines := []string{
		accentStyle.Render("Large Prefetch"),
		"",
		fmt.Sprintf("%s meets warning threshold %d", mutate.Pluralize(s.count, "loaded row"), s.threshold),
		"",
		fmt.Sprintf("[%s] dismiss further warnings for this batch", checked),
		"",
		dimStyle.Render("enter continue | space toggle | esc cancel"),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *prefetchWarningScreen) setSize(w, h int) {
	s.width = w
}

func (s *prefetchWarningScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{
		m.browse.Session.Keys.Select,
		key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "toggle")),
		m.browse.Session.Keys.Back,
	}
}
