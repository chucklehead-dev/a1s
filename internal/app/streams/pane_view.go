package streams

// Pane rendering: size propagation, column layout, row projection, the
// header line, the composed view, peek content, and help bindings. The
// pane's state machine stays in screen_pane.go.

import (
	"encoding/json"
	"fmt"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/props"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

// peekContent renders an event's Detail through the detail/YAML machinery
// when it is a JSON document (CloudTrail events, structured log lines);
// plain log text renders as-is.
func peekContent(e StreamEvent) string {
	detail := e.Detail
	if detail == "" {
		return "(no detail)"
	}
	if json.Valid([]byte(detail)) {
		if pretty := props.PropertiesToYAML(detail); pretty != "" {
			return pretty
		}
	}
	return detail
}

func (s *PaneScreen) SetSize(w, h int) {
	s.width = w
	s.height = h
	s.Tbl.SetWidth(w)
	// One line is reserved for the pane header in view().
	bodyH := h - 1
	if bodyH < 1 {
		bodyH = 1
	}
	s.Tbl.SetHeight(bodyH)
	s.Tbl.SetColumns(s.columns())
	s.peekVP.SetWidth(w)
	s.peekVP.SetHeight(bodyH)
	s.filter.SetWidth(w)
	s.savePrompt.SetWidth(w)
	s.cols.setSize(w, h)
}

const (
	paneTimeWidth  = 19
	paneActorWidth = 18
)

// columns lays the table out per source kind. Trail-shaped tables (the `H`
// history pane and the `:changes` watch feed) render the operator-selected
// catalog columns (column picking, `c`); kinesis, stack events, and alarms
// carry fixed three-column layouts (Timestamp | <actor> | <summary>); log
// rows are two-column.
func (s *PaneScreen) columns() []table.Column {
	w := s.width
	if w <= 0 {
		w = 100
	}
	if s.trailShaped() {
		return s.trailColumns(w)
	}
	if actor, summary, ok := threeColTitles(s.Kind); ok {
		summaryW := w - paneTimeWidth - paneActorWidth - 6
		if summaryW < 20 {
			summaryW = 20
		}
		return []table.Column{
			{Title: "Timestamp", Width: paneTimeWidth},
			{Title: actor, Width: paneActorWidth},
			{Title: summary, Width: summaryW},
		}
	}
	summary := w - paneTimeWidth - 4
	if summary < 20 {
		summary = 20
	}
	return []table.Column{
		{Title: "Timestamp", Width: paneTimeWidth},
		{Title: "Summary", Width: summary},
	}
}

// threeColTitles names the fixed three-column layouts: the middle (actor)
// and trailing (summary) column titles per source kind. ok=false for the
// two-column and trail-shaped kinds.
func threeColTitles(kind Kind) (actor, summary string, ok bool) {
	switch kind {
	case KindKinesis:
		return "Partition Key", "Summary", true
	case KindStack:
		// timestamp / logical resource id / resource status; the status
		// REASON lives in the peek detail.
		return "Logical ID", "Status", true
	case KindAlarms:
		return "Alarm", "Summary", true
	}
	return "", "", false
}

// trailColumns sizes the selected catalog columns into the pane width: the time
// column keeps its fixed width, and the remaining width is shared across the
// other selected columns (the last one absorbs the leftover, never below a
// floor) so the table fills the pane the way the fixed layouts did.
func (s *PaneScreen) trailColumns(w int) []table.Column {
	ids := s.trailColumnIDs()
	specs := make([]tableview.ColumnSpec, 0, len(ids))
	flexAssigned := false
	for _, id := range ids {
		col, _ := EventColumnByID(id)
		switch {
		case id == "time":
			specs = append(specs, tableview.ColumnSpec{Title: col.Title, Width: paneTimeWidth})
		case !flexAssigned && id == lastNonTimeID(ids):
			specs = append(specs, tableview.ColumnSpec{Title: col.Title, FlexMin: 18})
			flexAssigned = true
		default:
			specs = append(specs, tableview.ColumnSpec{Title: col.Title, Width: paneActorWidth})
		}
	}
	return tableview.FlexColumns(w, specs)
}

// lastNonTimeID returns the last selected id that is not the time column — the
// one that flexes to absorb leftover width. Falls back to the final id.
func lastNonTimeID(ids []string) string {
	last := ""
	for _, id := range ids {
		if id != "time" {
			last = id
		}
	}
	if last == "" && len(ids) > 0 {
		return ids[len(ids)-1]
	}
	return last
}

// trailColumnIDs is the effective selected column id set, defaulting to the
// catalog default when unset (defensive: OpenPane seeds it for trail).
func (s *PaneScreen) trailColumnIDs() []string {
	if len(s.Columns) == 0 {
		return DefaultEventColumnIDs()
	}
	return s.Columns
}

func (s *PaneScreen) rebuildRows() {
	rows := make([]table.Row, 0, len(s.Events))
	for _, e := range s.Events {
		rows = append(rows, s.rowFor(e))
	}
	cursor := s.Tbl.Cursor()
	// Changing between stream kinds can change the column count. Clear stale
	// rows first so bubbles/table never renders old rows against new columns.
	s.Tbl.SetRows(nil)
	s.Tbl.SetColumns(s.columns())
	s.Tbl.SetRows(rows)
	if cursor >= len(rows) {
		cursor = len(rows) - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	s.Tbl.SetCursor(cursor)
}

// rowFor projects one event into a table row matching the current column
// layout. Trail-shaped tables project the selected catalog columns; the
// three-column kinds (kinesis, stack events, alarms) project
// Timestamp | Actor | Summary; logs are Timestamp | Summary.
func (s *PaneScreen) rowFor(e StreamEvent) table.Row {
	ts := e.Timestamp.UTC().Format("2006-01-02 15:04:05")
	if s.trailShaped() {
		ids := s.trailColumnIDs()
		doc := parseTrailDoc(e.Detail)
		row := make(table.Row, 0, len(ids))
		for _, id := range ids {
			row = append(row, eventCell(id, e, doc))
		}
		return row
	}
	if _, _, ok := threeColTitles(s.Kind); ok {
		return table.Row{ts, e.Actor, e.Summary}
	}
	return table.Row{ts, e.Summary}
}

// headerLine summarizes the pane state: source kind, target, window preset,
// count, and follow/loading state. Pure function of screen state.
func (s *PaneScreen) headerLine(styles theme.Styles) string {
	label := fmt.Sprintf("%s(%s)[%s]", s.Kind, s.Target, PresetLabel(WindowPresets[s.Preset]))
	if s.Pattern != "" {
		label += " /" + s.Pattern
	}
	state := fmt.Sprintf("%d events", len(s.Events))
	if s.Loading {
		state += " · loading…"
	}
	if s.Follow {
		if s.Tail != nil {
			state += " · following (live)"
		} else {
			state += " · following"
		}
	}
	if s.Peeking() {
		state += " · peek (esc to return)"
	}
	line := styles.Accent.Render(label) + " " + styles.Dim.Render(state)
	if s.width > 0 {
		line = lipgloss.NewStyle().MaxWidth(s.width).Render(line)
	}
	return line
}

func (c *Component) PaneView() string {
	s := &c.Pane
	styles := c.Session.Styles
	if s.Err != "" {
		return lipgloss.JoinVertical(lipgloss.Left,
			s.headerLine(styles),
			styles.Err.Render("⚠ could not load events:\n\n"+s.Err))
	}
	body := s.Tbl.View()
	if s.Peeking() {
		body = s.peekVP.View()
	} else if len(s.Events) == 0 && !s.Loading {
		body = styles.Dim.Render("no events in window — widen with '[' or refresh with 'r'")
	}
	head := s.headerLine(styles)
	if s.FilterEntry {
		// The filter prompt takes the header's reserved line so the body
		// height contract stays honest.
		head = styles.Accent.Render("filter/ ") + s.filter.Value() + styles.Dim.Render("▌")
	}
	if s.SaveEntry {
		// The save-path prompt likewise takes the header's reserved line.
		head = styles.Accent.Render("save→ ") + s.savePrompt.Value() + styles.Dim.Render("▌")
	}
	pane := lipgloss.JoinVertical(lipgloss.Left, head, body)
	if s.cols.Active() {
		// The column picker renders as a centered modal box over the pane.
		return tuimodal.Framed(s.cols.view(styles), s.width, s.height, styles.TableBorder)
	}
	return pane
}

// PaneHelpBindings is the pane's live binding set in footer display order.
func (c *Component) PaneHelpBindings() []key.Binding {
	km := c.Session.Keys
	if c.Pane.cols.Active() {
		return c.Pane.cols.helpBindings(km)
	}
	bindings := []key.Binding{km.Up, km.Down, PeekKey, km.Back, RefreshKey, RangeKey}
	if c.Pane.Source != nil && c.Pane.Source.CanFollow() {
		bindings = append(bindings, FollowKey)
	}
	if paneCanProduce(c.Pane.Kind) {
		bindings = append(bindings, km.Produce)
		// U = produce a record from a picked file (Kinesis only; SFN starts
		// from $EDITOR JSON, not a generic byte body).
		if c.Pane.Kind == KindKinesis {
			bindings = append(bindings, paneFromFileBinding)
		}
	}
	if c.Pane.trailShaped() {
		bindings = append(bindings, km.Columns)
	}
	if _, ok := c.Pane.Source.(Filterable); ok {
		bindings = append(bindings, FilterKey)
	}
	// ctrl+s saves the visible events (or the selected Kinesis record).
	bindings = append(bindings, paneSaveBinding(km.Save))
	return bindings
}

// paneFromFileBinding is the Kinesis produce-from-file help hint (U upload key).
var paneFromFileBinding = key.NewBinding(key.WithKeys("U"), key.WithHelp("shift+u", "from file"))

// paneSaveBinding renders the save action's pane hint with a kind-neutral verb.
func paneSaveBinding(save key.Binding) key.Binding {
	return key.NewBinding(key.WithKeys(save.Keys()...), key.WithHelp(save.Help().Key, "save"))
}

// paneCanProduce reports whether the pane's source accepts a produce ('+')
// action — a Kinesis stream (PutRecord) or a Step Functions executions stream
// (StartExecution). Drives the pane's produce help binding so the action is
// discoverable while tailing.
func paneCanProduce(kind Kind) bool {
	return kind == KindKinesis || kind == KindSFN
}

// PaneHelpLayout splits pane help into header actions and footer navigation.
func (c *Component) PaneHelpLayout() keys.HelpLayout {
	km := c.Session.Keys
	if c.Pane.cols.Active() {
		return keys.HelpLayout{
			Header: []key.Binding{colMarkHelpBinding, colSaveHelpBinding, colCancelHelpBinding},
			Footer: []key.Binding{km.Up, km.Down, colMoveUpHelpBinding, colMoveDownHelpBinding},
		}
	}
	header := []key.Binding{RefreshKey, RangeKey}
	if c.Pane.Source != nil && c.Pane.Source.CanFollow() {
		header = append(header, FollowKey)
	}
	if paneCanProduce(c.Pane.Kind) {
		header = append(header, km.Produce)
		if c.Pane.Kind == KindKinesis {
			header = append(header, paneFromFileBinding)
		}
	}
	if c.Pane.trailShaped() {
		header = append(header, km.Columns)
	}
	if _, ok := c.Pane.Source.(Filterable); ok {
		header = append(header, FilterKey)
	}
	header = append(header, paneSaveBinding(km.Save))
	return keys.HelpLayout{
		Header: header,
		Footer: []key.Binding{km.Up, km.Down, PeekKey, km.Back},
	}
}
