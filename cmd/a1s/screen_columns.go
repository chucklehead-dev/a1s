package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"strconv"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

const implicitIdentifierColumn = "Identifier"

// columnPickerScreen is the single-table column picker overlay. Each row is a
// candidate column; marked rows are visible columns and row order is display
// order. The implicit Identifier row is rendered as required but is not saved in
// resourceList.cols because the resource table already owns Identifier as its
// fixed first column.
//
// The picker edits a working copy: enter saves (apply + persist + re-render),
// esc discards. Keys: space toggles the current row, ctrl+space marks a range,
// ctrl+\ clears marks, delete/backspace unmarks, shift+↑/↓ or K/J reorders rows,
// enter saves, esc discards.
type columnPickerScreen struct {
	tbl     table.Model
	choices []columnChoice
	w, h    int
}

type columnChoice struct {
	name     string
	selected bool
	required bool
	implicit bool
}

func newColumnPickerScreen() columnPickerScreen {
	styles := theme.TableStyles()
	styles.Header = styles.Header.Padding(0)
	styles.Cell = styles.Cell.Padding(0)
	return columnPickerScreen{
		tbl: table.New(table.WithFocused(true), table.WithStyles(styles)),
	}
}

// open builds the single working-copy table. Current selected columns keep their
// saved order; all other available candidates follow in schema/observed order.
func (s *columnPickerScreen) open(available, current []string) tea.Cmd {
	s.choices = buildColumnChoices(available, current)
	s.tbl.SetCursor(0)
	s.rebuildRows()
	return nil
}

// setAvailable refreshes candidate rows when a schema arrives after open. The
// current marked rows are preserved; unmarked candidates are replaced by the new
// schema/observed order.
func (s *columnPickerScreen) setAvailable(available []string) tea.Cmd {
	current := s.selectedNames()
	cursor := s.tbl.Cursor()
	s.choices = buildColumnChoices(available, current)
	if cursor >= len(s.choices) {
		cursor = len(s.choices) - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	s.tbl.SetCursor(cursor)
	s.rebuildRows()
	return nil
}

func buildColumnChoices(available, current []string) []columnChoice {
	selected := make(map[string]bool, len(current))
	seen := make(map[string]bool, len(available)+len(current)+1)
	choices := []columnChoice{{
		name:     implicitIdentifierColumn,
		selected: true,
		required: true,
		implicit: true,
	}}
	seen[implicitIdentifierColumn] = true

	for _, name := range current {
		if name == "" || seen[name] {
			continue
		}
		selected[name] = true
		seen[name] = true
		choices = append(choices, columnChoice{name: name, selected: true})
	}
	for _, name := range available {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		choices = append(choices, columnChoice{name: name, selected: selected[name]})
	}
	return choices
}

func (s *columnPickerScreen) setSize(w, h int) {
	s.w, s.h = w, h
	tableH := h - 2
	if tableH < 1 {
		tableH = 1
	}
	s.tbl.SetWidth(w)
	s.tbl.SetHeight(tableH)
	s.rebuildRows()
}

func (s *columnPickerScreen) update(m *model, msg tea.Msg) tea.Cmd {
	if sm, ok := msg.(schemaLoadedMsg); ok {
		// Drop a schema that arrived for a different (scope, type) than the picker
		// is now open on — e.g. the user opened the picker for type A, backed out,
		// switched to type B, and reopened before A's describe returned. The schema
		// fetch bypasses the fetcher's generation guard, so it needs the same
		// scopeKey/typeName guard every other loader uses; without it a stale schema
		// repaints the table with the wrong type's columns.
		if sm.ScopeKey != m.browseScopeKey() || sm.TypeName != m.aws.typeName {
			return nil
		}
		m.spinnerActive = false
		avail := sm.Columns
		if len(avail) == 0 {
			// Schema unavailable: fall back to property names observed across
			// already-fetched resource details for this type.
			avail = m.observedColumns()
			if len(avail) > 0 {
				m.status = "schema unavailable; columns from observed data"
			}
		}
		m.browse.Session.SchemaCols[m.schemaKey(sm.TypeName)] = avail
		return s.setAvailable(browse.WithMetadataColumns(avail))
	}

	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if browse.MarkRangeKey(keyMsg) {
			s.markRangeToCursor()
			return nil
		}
		if browse.ClearMarksKey(keyMsg) {
			s.clearMarks()
			return nil
		}
		if browse.ToggleMarkKey(keyMsg) {
			s.toggleCurrentMark()
			return nil
		}
		switch keyMsg.String() {
		case "enter":
			// Save the working copy.
			return m.applyColumns(s.selectedNames())
		case "esc":
			// Discard: working copy is thrown away by closing the overlay.
			m.closeOverlay()
			return nil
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

	var cmd tea.Cmd
	s.tbl, cmd = s.tbl.Update(msg)
	s.rebuildRows()
	return cmd
}

func (s *columnPickerScreen) columns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	return contextColumns(w, []columnSpec{
		{Title: "", Width: 2},
		{Title: "", Width: 2},
		{Title: "COLUMN", Width: 28},
		{Title: "ORDER", Width: 6},
		{Title: "NOTES", FlexMin: 12},
	})
}

func (s *columnPickerScreen) rebuildRows() {
	rows := make([]table.Row, 0, len(s.choices))
	cursor := s.tbl.Cursor()
	order := 0
	for i, choice := range s.choices {
		marked := choice.required || choice.selected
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
		rows = append(rows, table.Row{cursorMark, mark, choice.name, orderLabel, columnChoiceNote(choice)})
	}
	tableview.ReplaceData(&s.tbl, s.columns(), rows)
}

func columnChoiceNote(choice columnChoice) string {
	switch {
	case choice.required:
		return "required resource identifier"
	case browse.IsMetadataColumn(choice.name) && choice.selected:
		return "group default; optional when browsing a single RegionScope"
	case browse.IsMetadataColumn(choice.name):
		return "origin metadata column"
	case choice.selected:
		return "selected display column"
	default:
		return "available"
	}
}

func (s *columnPickerScreen) toggleCurrentMark() {
	idx := s.tbl.Cursor()
	if idx < 0 || idx >= len(s.choices) {
		return
	}
	if s.choices[idx].required {
		return
	}
	s.choices[idx].selected = !s.choices[idx].selected
	s.rebuildRows()
}

func (s *columnPickerScreen) unmarkCurrent() {
	idx := s.tbl.Cursor()
	if idx < 0 || idx >= len(s.choices) {
		return
	}
	if s.choices[idx].required || !s.choices[idx].selected {
		return
	}
	s.choices[idx].selected = false
	s.rebuildRows()
}

func (s *columnPickerScreen) markRangeToCursor() {
	cursor := s.tbl.Cursor()
	if cursor < 0 || cursor >= len(s.choices) {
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
		if s.choices[i].required {
			continue
		}
		s.choices[i].selected = true
	}
	s.rebuildRows()
}

func (s *columnPickerScreen) nearestMarked(cursor int) int {
	best := -1
	bestDist := len(s.choices) + 1
	for i, choice := range s.choices {
		if !choice.required && !choice.selected {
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

func (s *columnPickerScreen) clearMarks() {
	for i := range s.choices {
		if s.choices[i].required {
			continue
		}
		s.choices[i].selected = false
	}
	s.rebuildRows()
}

// move swaps the highlighted row with its neighbour delta away, keeping the
// cursor on the moved item. The implicit Identifier row remains pinned at top.
func (s *columnPickerScreen) move(delta int) {
	i := s.tbl.Cursor()
	j := i + delta
	if i <= 0 || j <= 0 || i >= len(s.choices) || j >= len(s.choices) {
		return
	}
	s.choices[i], s.choices[j] = s.choices[j], s.choices[i]
	s.tbl.SetCursor(j)
	s.rebuildRows()
}

func (s *columnPickerScreen) selectedNames() []string {
	names := make([]string, 0, len(s.choices))
	for _, choice := range s.choices {
		if choice.implicit || choice.required || !choice.selected {
			continue
		}
		names = append(names, choice.name)
	}
	return names
}

func (s *columnPickerScreen) selectedSet() map[string]bool {
	set := make(map[string]bool)
	for _, n := range s.selectedNames() {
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
)

// helpBindings advertises the column picker's own verbs while it is the active
// overlay. It returns its own set (never falling back to the global keyMap, whose
// a/g/s/c hotkeys are not live under this overlay). help is unioned in by
// helpKeyMap (rendered in shellFooter).
func (s *columnPickerScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{
		m.browse.Session.Keys.Up, m.browse.Session.Keys.Down,
		colMarkHelpBinding, colMarkRangeHelpBinding, colClearMarksHelpBinding,
		colRemoveHelpBinding, colMoveUpHelpBinding, colMoveDownHelpBinding,
		colSaveHelpBinding, colCancelHelpBinding,
	}
}

func (s *columnPickerScreen) helpLayout(m *model) helpLayout {
	return helpLayout{
		Header: []key.Binding{colRemoveHelpBinding, colSaveHelpBinding, colCancelHelpBinding},
		Footer: []key.Binding{
			m.browse.Session.Keys.Up, m.browse.Session.Keys.Down,
			colMarkHelpBinding, colMarkRangeHelpBinding, colClearMarksHelpBinding,
			colMoveUpHelpBinding, colMoveDownHelpBinding,
		},
	}
}

func (s *columnPickerScreen) view(m *model) string {
	hintText := "Marked rows are visible columns. Reordering marked rows changes the rendered resource table order."
	if s.w > 0 {
		hintText = ansi.Truncate(hintText, s.w, "…")
	}
	hint := dimStyle.Render(hintText)
	return lipgloss.JoinVertical(lipgloss.Left, s.tbl.View(), "", hint)
}
