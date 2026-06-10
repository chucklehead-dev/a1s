package main

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

const resourceFilterDebounceDelay = 200 * time.Millisecond

// resourceFilterScreen is a prompt-only overlay used to filter the current
// resource table. The committed filter lives on resourceListScreen; this overlay
// owns only transient input and debounce sequencing.
type resourceFilterScreen struct {
	prompt tuiprompt.Model
	seq    int
}

func newResourceFilterScreen() resourceFilterScreen {
	return resourceFilterScreen{prompt: tuiprompt.New()}
}

func (s *resourceFilterScreen) open(m *model) tea.Cmd {
	s.prompt.SetCompletions(nil)
	s.prompt.SetValue(m.resourceList.filterQuery)
	m.overlay = overlayResourceFilter
	m.propagateSize()
	return s.prompt.Focus()
}

func (s *resourceFilterScreen) setSize(w, h int) {
	s.prompt.SetWidth(w)
}

func (s *resourceFilterScreen) update(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		before := s.prompt.Value()
		event, cmd := s.prompt.Update(msg)
		switch event.Kind {
		case tuiprompt.EventSubmit:
			s.seq++
			return tea.Batch(cmd, m.applyResourceFilter(event.Text), m.closeResourceFilter())
		case tuiprompt.EventCancel:
			s.seq++
			return tea.Batch(cmd, m.closeResourceFilter())
		}
		after := s.prompt.Value()
		if after != before {
			return tea.Batch(cmd, s.debounce(after))
		}
		return cmd
	}
	return nil
}

func (s *resourceFilterScreen) debounce(query string) tea.Cmd {
	s.seq++
	seq := s.seq
	return func() tea.Msg {
		time.Sleep(resourceFilterDebounceDelay)
		return resourceFilterDebouncedMsg{Seq: seq, Query: query}
	}
}

func (s *resourceFilterScreen) view(m *model) string {
	return strings.Join(tuishell.PromptBox(s.promptLine(), max(2, m.width), tuishell.BoxStyle{BorderColor: filterFrameColor}), "\n")
}

func (s *resourceFilterScreen) promptLine() string {
	return fmt.Sprintf("🍖/ %s_", s.prompt.Value())
}

func (s *resourceFilterScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.keys.Select, m.keys.Back}
}

func (m *model) openResourceFilter() tea.Cmd {
	if m.overlay != overlayNone || m.state != screenResourceList {
		return nil
	}
	return m.resourceFilter.open(m)
}

func (m *model) handleResourceFilterDebounced(msg resourceFilterDebouncedMsg) tea.Cmd {
	if msg.Seq != m.resourceFilter.seq || m.state != screenResourceList {
		return nil
	}
	return m.applyResourceFilter(msg.Query)
}

func (m *model) applyResourceFilter(query string) tea.Cmd {
	if m.state != screenResourceList {
		return nil
	}
	m.resourceList.applyFilter(m, strings.TrimSpace(query))
	return m.resourceList.ensureDetails(m)
}

func (m *model) closeResourceFilter() tea.Cmd {
	if m.overlay == overlayResourceFilter {
		m.overlay = overlayNone
		m.propagateSize()
	}
	return nil
}
