package browse

import (
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// ImplicitIdentifierColumn is the pinned, required first column.
const ImplicitIdentifierColumn = "Identifier"

// ColumnPicker is the single-table column picker overlay. Each row is a
// candidate column; marked rows are visible columns and row order is display
// order. The implicit Identifier row is rendered as required but is not saved in
// resourceList.cols because the resource table already owns Identifier as its
// fixed first column.
//
// The picker edits a working copy: enter saves (apply + persist + re-render),
// esc discards. Keys: space toggles the current row, ctrl+space marks a range,
// ctrl+\ clears marks, delete/backspace unmarks, shift+↑/↓ or K/J reorders rows,
// t opens the tag-key form (a tag column "tag:Key" joins the working copy
// selected), enter saves, esc discards.
type ColumnPicker struct {
	Tbl     table.Model
	Choices []Choice
	// TagForm collects a tag key while TagEntry is set; enter adds the
	// "tag:Key" column to the working copy (selected), esc cancels. Saving
	// the picker persists it like any other selected column.
	TagForm  form.Model
	TagEntry bool
	w, h     int
}

// tagKeyField names the tag form's single input.
const tagKeyField = "key"

// Choice is one candidate column in the picker's working copy.
type Choice struct {
	Name     string
	Selected bool
	Required bool
	Implicit bool
}

func NewColumnPicker() ColumnPicker {
	styles := theme.TableStyles()
	styles.Header = styles.Header.Padding(0)
	styles.Cell = styles.Cell.Padding(0)
	return ColumnPicker{
		Tbl:     table.New(table.WithFocused(true), table.WithStyles(styles)),
		TagForm: form.New([]form.FieldSpec{{Name: tagKeyField, Placeholder: "Team"}}),
	}
}

// open builds the single working-copy table. Current selected columns keep their
// saved order; all other available candidates follow in schema/observed order.
func (s *ColumnPicker) Open(available, current []string) tea.Cmd {
	s.Choices = buildColumnChoices(available, current)
	s.Tbl.SetCursor(0)
	s.closeTagEntry()
	s.RebuildRows()
	return nil
}

// setAvailable refreshes candidate rows when a schema arrives after open. The
// current marked rows are preserved; unmarked candidates are replaced by the new
// schema/observed order.
func (s *ColumnPicker) SetAvailable(available []string) tea.Cmd {
	current := s.SelectedNames()
	cursor := s.Tbl.Cursor()
	s.Choices = buildColumnChoices(available, current)
	if cursor >= len(s.Choices) {
		cursor = len(s.Choices) - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	s.Tbl.SetCursor(cursor)
	s.RebuildRows()
	return nil
}

func buildColumnChoices(available, current []string) []Choice {
	selected := make(map[string]bool, len(current))
	seen := make(map[string]bool, len(available)+len(current)+1)
	choices := []Choice{{
		Name:     ImplicitIdentifierColumn,
		Selected: true,
		Required: true,
		Implicit: true,
	}}
	seen[ImplicitIdentifierColumn] = true

	for _, name := range current {
		if name == "" || seen[name] {
			continue
		}
		selected[name] = true
		seen[name] = true
		choices = append(choices, Choice{Name: name, Selected: true})
	}
	for _, name := range available {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		choices = append(choices, Choice{Name: name, Selected: selected[name]})
	}
	return choices
}

// SetSize receives the BODY dimensions and sizes the picker for the centered
// modal frame it renders inside (overlayRenderCenteredModal): the table gets
// the modal's content width, and the height cap leaves room for the modal
// title line, the hint line, their separators, and the frame borders.
func (s *ColumnPicker) SetSize(w, h int) {
	s.w, s.h = tuimodal.ContentWidth(w), h
	s.Tbl.SetWidth(s.w)
	inputW := s.w - 4
	if inputW < 1 {
		inputW = 1
	}
	s.TagForm.SetWidth(inputW)
	s.RebuildRows()
}

// tableHeight is the working-copy table's render height: tall enough for the
// header plus every choice row, capped so the whole modal (title + table +
// hint + borders) still fits the body.
func (s *ColumnPicker) tableHeight() int {
	max := s.h - 4
	if max < 2 {
		max = 2 // bubbles table floor: header + one viewport line
	}
	want := len(s.Choices) + 1
	if want > max {
		want = max
	}
	if want < 2 {
		want = 2
	}
	return want
}

func (s *ColumnPicker) Update(h Host, msg tea.Msg) tea.Cmd {
	if sm, ok := msg.(SchemaColumnsMsg); ok {
		// Drop a schema that arrived for a different (scope, type) than the picker
		// is now open on — e.g. the user opened the picker for type A, backed out,
		// switched to type B, and reopened before A's describe returned. The schema
		// fetch bypasses the fetcher's generation guard, so it needs the same
		// scopeKey/typeName guard every other loader uses; without it a stale schema
		// repaints the table with the wrong type's columns.
		snap := h.Snapshot()
		if sm.ScopeKey != snap.Scope.CacheKey() || sm.TypeName != snap.TypeName {
			return nil
		}
		h.SetBusy(false)
		sess := h.Session()
		avail := sm.Columns
		if len(avail) == 0 {
			// Schema unavailable: fall back to property names observed across
			// already-fetched resource details for this type.
			if sess.Fetch != nil {
				avail = sess.Fetch.ObservedColumns(snap.Scope.CacheKey(), snap.TypeName)
			}
			if len(avail) > 0 {
				h.SetStatus("schema unavailable; columns from observed data")
			}
		}
		sess.SchemaCols[SchemaKeyFor(snap.Scope, sm.TypeName)] = avail
		return s.SetAvailable(WithMetadataColumns(avail))
	}

	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if s.TagEntry {
			// The tag form owns every key while open: enter adds the tag
			// column to the working copy, esc cancels, anything else (spaces
			// included — AWS tag keys may contain them) is text entry.
			switch keyMsg.String() {
			case "enter":
				s.addTagColumn(strings.TrimSpace(s.TagForm.Value(tagKeyField)))
				return nil
			case "esc":
				s.closeTagEntry()
				return nil
			}
			return s.TagForm.Update(msg)
		}
		if MarkRangeKey(keyMsg) {
			s.markRangeToCursor()
			return nil
		}
		if ClearMarksKey(keyMsg) {
			s.clearMarks()
			return nil
		}
		if ToggleMarkKey(keyMsg) {
			s.toggleCurrentMark()
			return nil
		}
		switch keyMsg.String() {
		case "enter":
			// Save the working copy.
			return h.ApplyColumns(s.SelectedNames())
		case "esc":
			// Discard: working copy is thrown away by closing the overlay.
			return h.GoBack()
		case "t":
			return s.openTagEntry()
		case "delete", "backspace":
			s.unmarkCurrent()
			return nil
		case "shift+up", "K":
			s.move(-1)
			return nil
		case "shift+down", "J":
			s.move(1)
			return nil
		}
	}
	if s.TagEntry {
		// Non-key messages (cursor blink) keep the form animated.
		return s.TagForm.Update(msg)
	}

	var cmd tea.Cmd
	s.Tbl, cmd = s.Tbl.Update(msg)
	s.RebuildRows()
	return cmd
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

func (s *ColumnPicker) columns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	return tableview.FlexColumns(w, []tableview.ColumnSpec{
		{Title: "", Width: 2},
		{Title: "", Width: 2},
		{Title: "COLUMN", Width: 28},
		{Title: "ORDER", FlexMin: 6},
	})
}

func (s *ColumnPicker) RebuildRows() {
	rows := make([]table.Row, 0, len(s.Choices))
	cursor := s.Tbl.Cursor()
	order := 0
	for i, choice := range s.Choices {
		marked := choice.Required || choice.Selected
		mark := ""
		if marked {
			mark = "*"
		}
		cursorMark := ""
		if i == cursor {
			cursorMark = ">"
		}
		orderLabel := "-"
		if marked {
			order++
			orderLabel = strconv.Itoa(order)
		}
		rows = append(rows, table.Row{cursorMark, mark, choice.Name, orderLabel})
	}
	s.Tbl.SetHeight(s.tableHeight())
	tableview.ReplaceData(&s.Tbl, s.columns(), rows)
}

func (s *ColumnPicker) toggleCurrentMark() {
	idx := s.Tbl.Cursor()
	if idx < 0 || idx >= len(s.Choices) {
		return
	}
	if s.Choices[idx].Required {
		return
	}
	s.Choices[idx].Selected = !s.Choices[idx].Selected
	s.RebuildRows()
}

func (s *ColumnPicker) unmarkCurrent() {
	idx := s.Tbl.Cursor()
	if idx < 0 || idx >= len(s.Choices) {
		return
	}
	if s.Choices[idx].Required || !s.Choices[idx].Selected {
		return
	}
	s.Choices[idx].Selected = false
	s.RebuildRows()
}

func (s *ColumnPicker) markRangeToCursor() {
	cursor := s.Tbl.Cursor()
	if cursor < 0 || cursor >= len(s.Choices) {
		return
	}
	anchor := s.nearestMarked(cursor)
	if anchor < 0 {
		s.toggleCurrentMark()
		return
	}
	start, end := anchor, cursor
	if start > end {
		start, end = end, start
	}
	for i := start; i <= end; i++ {
		if s.Choices[i].Required {
			continue
		}
		s.Choices[i].Selected = true
	}
	s.RebuildRows()
}

func (s *ColumnPicker) nearestMarked(cursor int) int {
	best := -1
	bestDist := len(s.Choices) + 1
	for i, choice := range s.Choices {
		if !choice.Required && !choice.Selected {
			continue
		}
		dist := i - cursor
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist || (dist == bestDist && (best < 0 || i < best)) {
			best = i
			bestDist = dist
		}
	}
	return best
}

func (s *ColumnPicker) clearMarks() {
	for i := range s.Choices {
		if s.Choices[i].Required {
			continue
		}
		s.Choices[i].Selected = false
	}
	s.RebuildRows()
}

// move swaps the highlighted row with its neighbour delta away, keeping the
// cursor on the moved item. The implicit Identifier row remains pinned at top.
func (s *ColumnPicker) move(delta int) {
	i := s.Tbl.Cursor()
	j := i + delta
	if i <= 0 || j <= 0 || i >= len(s.Choices) || j >= len(s.Choices) {
		return
	}
	s.Choices[i], s.Choices[j] = s.Choices[j], s.Choices[i]
	s.Tbl.SetCursor(j)
	s.RebuildRows()
}

func (s *ColumnPicker) SelectedNames() []string {
	names := make([]string, 0, len(s.Choices))
	for _, choice := range s.Choices {
		if choice.Implicit || choice.Required || !choice.Selected {
			continue
		}
		names = append(names, choice.Name)
	}
	return names
}

func (s *ColumnPicker) SelectedSet() map[string]bool {
	set := make(map[string]bool)
	for _, n := range s.SelectedNames() {
		set[n] = true
	}
	return set
}

// columnPicker help bindings are display-only: the picker handles these keys
// itself, so they exist purely so the context-sensitive header/footer advertise
// the picker's real verbs. Up/Down still come from the global keyMap (table nav).
var (
	colMarkHelpBinding = key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "mark"),
	)
	colMarkRangeHelpBinding = key.NewBinding(
		key.WithKeys("ctrl+space"),
		key.WithHelp("ctrl+space", "mark range"),
	)
	colClearMarksHelpBinding = key.NewBinding(
		key.WithKeys("ctrl+\\"),
		key.WithHelp("ctrl+\\", "clear mark"),
	)
	colRemoveHelpBinding = key.NewBinding(
		key.WithKeys("delete"),
		key.WithHelp("delete", "unmark"),
	)
	colMoveUpHelpBinding = key.NewBinding(
		key.WithKeys("shift+up", "K"),
		key.WithHelp("shift+up", "move up"),
	)
	colMoveDownHelpBinding = key.NewBinding(
		key.WithKeys("shift+down", "J"),
		key.WithHelp("shift+down", "move down"),
	)
	colSaveHelpBinding = key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "save"),
	)
	colCancelHelpBinding = key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "cancel"),
	)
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

// helpBindings advertises the column picker's own verbs while it is the active
// overlay. It returns its own set (never falling back to the global keyMap, whose
// a/g/s/c hotkeys are not live under this overlay). help is unioned in by
// helpKeyMap (rendered in shellFooter).
func (s *ColumnPicker) HelpBindings(h Host) []key.Binding {
	if s.TagEntry {
		return []key.Binding{colTagAddHelpBinding, colTagCancelHelpBinding}
	}
	return []key.Binding{
		h.Session().Keys.Up, h.Session().Keys.Down,
		colMarkHelpBinding, colMarkRangeHelpBinding, colClearMarksHelpBinding,
		colRemoveHelpBinding, colTagHelpBinding, colMoveUpHelpBinding, colMoveDownHelpBinding,
		colSaveHelpBinding, colCancelHelpBinding,
	}
}

func (s *ColumnPicker) HelpLayout(h Host) keys.HelpLayout {
	if s.TagEntry {
		return keys.HelpLayout{
			Header: []key.Binding{colTagAddHelpBinding, colTagCancelHelpBinding},
		}
	}
	return keys.HelpLayout{
		Header: []key.Binding{colRemoveHelpBinding, colTagHelpBinding, colSaveHelpBinding, colCancelHelpBinding},
		Footer: []key.Binding{
			h.Session().Keys.Up, h.Session().Keys.Down,
			colMarkHelpBinding, colMarkRangeHelpBinding, colClearMarksHelpBinding,
			colMoveUpHelpBinding, colMoveDownHelpBinding,
		},
	}
}

// View renders the picker's modal content. The first line is the modal
// frame's title (tuimodal.TitleAndBody splits it off); the resource list
// stays visible behind the centered box.
func (s *ColumnPicker) View(h Host) string {
	st := h.Session().Styles
	if s.TagEntry {
		return lipgloss.JoinVertical(lipgloss.Left,
			st.Accent.Render("Tag Column"),
			"",
			st.Dim.Render("Tag key (column renders the tag's value, e.g. tag:Team)"),
			s.TagForm.InputView(tagKeyField),
			"",
			st.Dim.Render("enter add | esc cancel"),
		)
	}
	hintText := "Marked rows are visible columns. Reordering marked rows changes the rendered resource table order."
	if s.w > 0 {
		hintText = ansi.Truncate(hintText, s.w, "…")
	}
	hint := st.Dim.Render(hintText)
	return lipgloss.JoinVertical(lipgloss.Left,
		st.Accent.Render("Columns"),
		"",
		s.Tbl.View(),
		"",
		hint,
	)
}
