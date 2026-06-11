package browse

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
	tuishell "github.com/chucklehead-dev/a1s/internal/tui/shell"
)

const filterDebounceDelay = 200 * time.Millisecond

// FilterScreen is a prompt-only overlay used to filter the current resource
// table. The committed filter lives on the list screen; this overlay owns only
// transient input, debounce sequencing, and the per-session submit history
// (recalled with up/down while the input is empty). Submit/cancel are
// reported as FilterEvents — the app-side adapter applies the filter and
// closes the overlay (both app-level concerns). The query grammar (substring
// / `re:` regex / `~` fuzzy / leading `!` inverse) is parsed by the list
// side; see filter_match.go.
type FilterScreen struct {
	prompt tuiprompt.Model
	seq    int
}

func NewFilterScreen() FilterScreen {
	return FilterScreen{prompt: tuiprompt.New()}
}

// Open seeds the prompt with the committed filter and focuses it. The caller
// flips the overlay state and re-propagates sizes.
func (s *FilterScreen) Open(current string) tea.Cmd {
	s.prompt.SetCompletions(nil)
	s.prompt.SetValue(current)
	return s.prompt.Focus()
}

func (s *FilterScreen) SetSize(w, h int) {
	s.prompt.SetWidth(w)
}

// FilterEventKind discriminates what a keypress did to the filter prompt.
type FilterEventKind int

const (
	FilterEventNone FilterEventKind = iota
	FilterEventSubmit
	FilterEventCancel
)

type FilterEvent struct {
	Kind  FilterEventKind
	Query string
}

func (s *FilterScreen) Update(msg tea.Msg) (FilterEvent, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		before := s.prompt.Value()
		event, cmd := s.prompt.Update(msg)
		switch event.Kind {
		case tuiprompt.EventSubmit:
			s.seq++
			// Per-session filter history, recalled with up/down on an empty
			// input (the prompt component owns dedup/cap/recall mechanics).
			s.prompt.RecordHistory(event.Text)
			return FilterEvent{Kind: FilterEventSubmit, Query: event.Text}, cmd
		case tuiprompt.EventCancel:
			s.seq++
			return FilterEvent{Kind: FilterEventCancel}, cmd
		}
		after := s.prompt.Value()
		if after != before {
			// Covers typed edits AND history recall: a recalled query previews
			// live through the same debounce as typing.
			return FilterEvent{}, tea.Batch(cmd, s.debounce(after))
		}
		return FilterEvent{}, cmd
	}
	return FilterEvent{}, nil
}

func (s *FilterScreen) debounce(query string) tea.Cmd {
	s.seq++
	seq := s.seq
	return func() tea.Msg {
		time.Sleep(filterDebounceDelay)
		return FilterDebouncedMsg{Seq: seq, Query: query}
	}
}

// Seq is the live debounce sequence; a FilterDebouncedMsg with an older Seq is
// stale and must be dropped.
func (s *FilterScreen) Seq() int { return s.seq }

// Focused reports whether the prompt currently captures text entry.
func (s *FilterScreen) Focused() bool { return s.prompt.Focused() }

// Value is the transient (uncommitted) prompt text.
func (s *FilterScreen) Value() string { return s.prompt.Value() }

func (s *FilterScreen) View(h Host, width int) string {
	return strings.Join(tuishell.PromptBox(s.PromptLine(), max(2, width), tuishell.BoxStyle{BorderColor: h.Session().Styles.FilterFrame}), "\n")
}

func (s *FilterScreen) PromptLine() string {
	return fmt.Sprintf("🍖/ %s_", s.prompt.Value())
}

func (s *FilterScreen) HelpBindings(h Host) []key.Binding {
	km := h.Session().Keys
	return []key.Binding{km.Select, km.Back}
}
