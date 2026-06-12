package streams

// The pane-local column picker for the trail-shaped event tables (the `H`
// history pane and the `:changes` watch feed). It is owned by the pane the way
// FollowKey and the range keys are — the pane handles `c` itself, sourced from
// the rebindable Columns binding on its Session, with no app overlay entry.
//
// The picker edits a working copy over the EventColumnCatalog: space toggles
// the current row, shift+up/down (or K/J) reorders, enter applies (the pane
// re-renders with the new column set), esc discards. The required columns
// (Time, Event Name) render marked and pinned and cannot be toggled off.
//
// v1 persistence is session-scoped: the chosen set lives on the PaneScreen for
// the pane's life and reseeds to the catalog default on each open. Config
// persistence is a documented follow-up.

import (
	"strconv"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
)

// eventColumnChoice is one catalog row in the picker's working copy.
type eventColumnChoice struct {
	col      EventColumn
	selected bool
}

// EventColumnPicker is the pane-local column-pick overlay. Open is a no-op
// unless the pane carries a trail-shaped table.
type EventColumnPicker struct {
	tbl     table.Model
	choices []eventColumnChoice
	open    bool
	w, h    int
}

func newEventColumnPicker() EventColumnPicker {
	styles := theme.TableStyles()
	styles.Header = styles.Header.Padding(0)
	styles.Cell = styles.Cell.Padding(0)
	return EventColumnPicker{
		tbl: table.New(table.WithFocused(true), table.WithStyles(styles)),
	}
}

// Open builds the working copy from the current selection (in selection order,
// then the remaining catalog entries in catalog order) and shows the picker.
func (p *EventColumnPicker) Open(current []string) {
	p.choices = buildEventColumnChoices(current)
	p.tbl.SetCursor(0)
	p.open = true
	p.rebuildRows()
}

// Active reports whether the picker overlay is capturing keys.
func (p *EventColumnPicker) Active() bool { return p.open }

func (p *EventColumnPicker) close() { p.open = false }

func buildEventColumnChoices(current []string) []eventColumnChoice {
	selected := make(map[string]bool, len(current))
	seen := make(map[string]bool, len(EventColumnCatalog))
	choices := make([]eventColumnChoice, 0, len(EventColumnCatalog))
	for _, id := range current {
		col, ok := EventColumnByID(id)
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		selected[id] = true
		choices = append(choices, eventColumnChoice{col: col, selected: true})
	}
	for _, col := range EventColumnCatalog {
		if seen[col.ID] {
			continue
		}
		seen[col.ID] = true
		choices = append(choices, eventColumnChoice{col: col, selected: selected[col.ID]})
	}
	return choices
}

// selectedIDs returns the marked column ids in working-copy order, with the
// required columns forced in (NormalizeEventColumnIDs is the final gate).
func (p *EventColumnPicker) selectedIDs() []string {
	ids := make([]string, 0, len(p.choices))
	for _, c := range p.choices {
		if c.selected || c.col.Required {
			ids = append(ids, c.col.ID)
		}
	}
	return NormalizeEventColumnIDs(ids)
}

func (p *EventColumnPicker) setSize(w, h int) {
	p.w, p.h = tuimodal.ContentWidth(w), h
	p.tbl.SetWidth(p.w)
	if p.open {
		p.rebuildRows()
	}
}

func (p *EventColumnPicker) tableHeight() int {
	maxH := p.h - 4
	if maxH < 2 {
		maxH = 2
	}
	want := len(p.choices) + 1
	if want > maxH {
		want = maxH
	}
	if want < 2 {
		want = 2
	}
	return want
}

func (p *EventColumnPicker) columns() []table.Column {
	w := p.w
	if w <= 0 {
		w = 100
	}
	return tableview.FlexColumns(w, []tableview.ColumnSpec{
		{Title: "", Width: 2},
		{Title: "", Width: 2},
		{Title: "COLUMN", Width: 24},
		{Title: "ORDER", FlexMin: 6},
	})
}

func (p *EventColumnPicker) rebuildRows() {
	rows := make([]table.Row, 0, len(p.choices))
	cursor := p.tbl.Cursor()
	order := 0
	for i, c := range p.choices {
		marked := c.selected || c.col.Required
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
		rows = append(rows, table.Row{cursorMark, mark, c.col.Title, orderLabel})
	}
	p.tbl.SetHeight(p.tableHeight())
	tableview.ReplaceData(&p.tbl, p.columns(), rows)
}

// update drives the picker. It returns applied=true with the chosen ids when
// enter saves, and closed=true when enter or esc dismisses the overlay.
func (p *EventColumnPicker) update(msg tea.Msg) (applied bool, ids []string, closed bool) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		var cmd tea.Cmd
		p.tbl, cmd = p.tbl.Update(msg)
		_ = cmd
		return false, nil, false
	}
	switch keyMsg.String() {
	case "enter":
		ids := p.selectedIDs()
		p.close()
		return true, ids, true
	case "esc":
		p.close()
		return false, nil, true
	case " ", "space":
		p.toggleCurrent()
		return false, nil, false
	case "shift+up", "K":
		p.move(-1)
		return false, nil, false
	case "shift+down", "J":
		p.move(1)
		return false, nil, false
	}
	var cmd tea.Cmd
	p.tbl, cmd = p.tbl.Update(msg)
	_ = cmd
	p.rebuildRows()
	return false, nil, false
}

func (p *EventColumnPicker) toggleCurrent() {
	i := p.tbl.Cursor()
	if i < 0 || i >= len(p.choices) {
		return
	}
	if p.choices[i].col.Required {
		return
	}
	p.choices[i].selected = !p.choices[i].selected
	p.rebuildRows()
}

// move swaps the highlighted row with its neighbour delta away, keeping the
// cursor on the moved item.
func (p *EventColumnPicker) move(delta int) {
	i := p.tbl.Cursor()
	j := i + delta
	if i < 0 || j < 0 || i >= len(p.choices) || j >= len(p.choices) {
		return
	}
	p.choices[i], p.choices[j] = p.choices[j], p.choices[i]
	p.tbl.SetCursor(j)
	p.rebuildRows()
}

// Pane-local column-pick help bindings (display-only; the picker owns these).
var (
	colMarkHelpBinding = key.NewBinding(
		key.WithKeys("space"),
		key.WithHelp("space", "toggle"),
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
		key.WithHelp("enter", "apply"),
	)
	colCancelHelpBinding = key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "cancel"),
	)
)

// helpBindings advertises the picker's verbs while it is the active pane state.
func (p *EventColumnPicker) helpBindings(km keys.Map) []key.Binding {
	return []key.Binding{
		km.Up, km.Down,
		colMarkHelpBinding, colMoveUpHelpBinding, colMoveDownHelpBinding,
		colSaveHelpBinding, colCancelHelpBinding,
	}
}

// view renders the picker as a centered-modal body: a title line, the working
// table, and a hint line.
func (p *EventColumnPicker) view(styles theme.Styles) string {
	hintText := "Marked rows are visible columns. Time and Event Name are required."
	if p.w > 0 {
		hintText = ansi.Truncate(hintText, p.w, "…")
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		styles.Accent.Render("Event Columns"),
		"",
		p.tbl.View(),
		"",
		styles.Dim.Render(hintText),
	)
}
