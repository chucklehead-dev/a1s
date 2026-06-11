package browse

// The column picker's tag-key form: `t` opens a one-field internal/tui/form
// input rendered as the picker modal's content; enter adds the "tag:Key"
// column to the working copy selected, esc cancels. Split from
// screen_columns.go along the tag-form ownership seam.

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/theme"
)

// tagKeyField names the tag form's single input.
const tagKeyField = "key"

// updateTagEntry owns every key while the tag form is open: enter adds the
// tag column to the working copy, esc cancels, anything else (spaces
// included — AWS tag keys may contain them) is text entry.
func (s *ColumnPicker) updateTagEntry(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		s.addTagColumn(strings.TrimSpace(s.TagForm.Value(tagKeyField)))
		return nil
	case "esc":
		s.closeTagEntry()
		return nil
	}
	return s.TagForm.Update(msg)
}

// openTagEntry opens the tag-key form with a cleared field.
func (s *ColumnPicker) openTagEntry() tea.Cmd {
	s.TagEntry = true
	s.TagForm.SetValue(tagKeyField, "")
	return s.TagForm.Focus(tagKeyField)
}

// closeTagEntry dismisses the tag form without touching the working copy.
func (s *ColumnPicker) closeTagEntry() {
	s.TagEntry = false
	s.TagForm.Blur()
}

// addTagColumn adds (or re-marks) the "tag:key" column in the working copy,
// selected, parking the cursor on it. An empty key just cancels. Persistence
// stays with the picker's normal enter-save.
func (s *ColumnPicker) addTagColumn(key string) {
	s.closeTagEntry()
	if key == "" {
		return
	}
	name := TagColumnName(key)
	for i := range s.Choices {
		if s.Choices[i].Name != name {
			continue
		}
		s.Choices[i].Selected = true
		s.Tbl.SetCursor(i)
		s.RebuildRows()
		return
	}
	s.Choices = append(s.Choices, Choice{Name: name, Selected: true})
	// Rebuild before moving the cursor: the table clamps SetCursor to its
	// CURRENT row count, which doesn't include the appended row yet.
	s.RebuildRows()
	s.Tbl.SetCursor(len(s.Choices) - 1)
	s.RebuildRows()
}

// TextEntryFocused reports whether the tag-key form captures text entry (the
// overlay registry's text-entry gate, so global single-char hotkeys don't
// fire while typing a tag key).
func (s *ColumnPicker) TextEntryFocused() bool {
	return s.TagEntry && s.TagForm.Focused(tagKeyField)
}

// tagEntryView is the picker modal's content while the tag form is open; the
// first line becomes the modal frame title (tuimodal.TitleAndBody).
func (s *ColumnPicker) tagEntryView(st theme.Styles) string {
	return lipgloss.JoinVertical(lipgloss.Left,
		st.Accent.Render("Tag Column"),
		"",
		st.Dim.Render("Tag key (column renders the tag's value, e.g. tag:Team)"),
		s.TagForm.InputView(tagKeyField),
		"",
		st.Dim.Render("enter add | esc cancel"),
	)
}

// Display-only help bindings for the tag form (the picker handles the keys
// itself; see the note above the picker's other help bindings).
var (
	colTagHelpBinding = key.NewBinding(
		key.WithKeys("t"),
		key.WithHelp("t", "tag column"),
	)
	colTagAddHelpBinding = key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "add"),
	)
	colTagCancelHelpBinding = key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "cancel"),
	)
)
