package mutate

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// DeleteFailureDecision is the paused-batch overlay's outcome.
type DeleteFailureDecision int

const (
	DeleteFailureContinue DeleteFailureDecision = iota
	DeleteFailureRetry
	DeleteFailureAbort
)

// DeleteErrorScreen pauses a row batch (delete or bulk tag update) on a
// failure: abort, retry the failed target, or continue, with an
// ignore-further-errors toggle. The title reads from the batch's op.
type DeleteErrorScreen struct {
	ignoreFurtherErrors bool
	w, h                int
}

func (s *DeleteErrorScreen) Open(ignoreFurtherErrors bool) {
	s.ignoreFurtherErrors = ignoreFurtherErrors
}

func (s *DeleteErrorScreen) SetSize(w, h int) { s.w, s.h = w, h }

// UpdateDeleteError drives the decision overlay. It lives on Component
// because every decision resolves against the batch state.
func (c *Component) UpdateDeleteError(h Host, msg tea.Msg) tea.Cmd {
	s := &c.DeleteError
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "i", " ":
		s.ignoreFurtherErrors = !s.ignoreFurtherErrors
		return nil
	case "a", "esc":
		return c.ResolveDeleteBatchFailure(h, DeleteFailureAbort, s.ignoreFurtherErrors)
	case "r":
		return c.ResolveDeleteBatchFailure(h, DeleteFailureRetry, s.ignoreFurtherErrors)
	case "c", "enter":
		return c.ResolveDeleteBatchFailure(h, DeleteFailureContinue, s.ignoreFurtherErrors)
	}
	return nil
}

func (s *DeleteErrorScreen) View(h Host, batch DeleteBatchState) string {
	st := h.Session().Styles
	target := DeleteTarget{}
	if idx := batch.FailedIndex; idx >= 0 && idx < len(batch.Targets) {
		target = batch.Targets[idx]
	}
	check := "[ ]"
	if s.ignoreFurtherErrors {
		check = "[x]"
	}
	title := "⚠ Delete failed"
	if batch.Op == BatchTag {
		title = "⚠ Tag update failed"
	}
	lines := []string{
		st.Err.Render(title),
		"",
		st.Dim.Render("scope:   ") + target.ContextAlias,
		st.Dim.Render("region:  ") + target.Region,
		st.Dim.Render("id:      ") + target.Ref.Identifier,
		"",
		st.Dim.Render("reason:"),
		batch.LastError,
		"",
		fmt.Sprintf("%s ignore further errors in this batch", check),
		"",
		st.Dim.Render("a abort · r retry · c/enter continue · i/space toggle"),
	}
	if s.w > 0 {
		for i, line := range lines {
			lines[i] = theme.Truncate(line, s.w)
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *DeleteErrorScreen) HelpBindings(h Host) []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "abort")),
		key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "retry")),
		key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "continue")),
		key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "ignore")),
	}
}
