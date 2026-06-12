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
}

const (
	paneTimeWidth  = 19
	paneActorWidth = 18
)

// columns lays the table out per source kind: trail and kinesis rows carry an
// Actor column (CloudTrail username / Kinesis partition key), log rows do not.
func (s *PaneScreen) columns() []table.Column {
	w := s.width
	if w <= 0 {
		w = 100
	}
	if s.Kind == KindTrail || s.Kind == KindKinesis {
		actorTitle := "Actor"
		if s.Kind == KindKinesis {
			actorTitle = "Partition Key"
		}
		summary := w - paneTimeWidth - paneActorWidth - 6
		if summary < 20 {
			summary = 20
		}
		return []table.Column{
			{Title: "Timestamp", Width: paneTimeWidth},
			{Title: actorTitle, Width: paneActorWidth},
			{Title: "Summary", Width: summary},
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

func (s *PaneScreen) rebuildRows() {
	rows := make([]table.Row, 0, len(s.Events))
	for _, e := range s.Events {
		ts := e.Timestamp.UTC().Format("2006-01-02 15:04:05")
		if s.Kind == KindTrail || s.Kind == KindKinesis {
			rows = append(rows, table.Row{ts, e.Actor, e.Summary})
		} else {
			rows = append(rows, table.Row{ts, e.Summary})
		}
	}
	cursor := s.Tbl.Cursor()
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
	return lipgloss.JoinVertical(lipgloss.Left, head, body)
}

// PaneHelpBindings is the pane's live binding set in footer display order.
func (c *Component) PaneHelpBindings() []key.Binding {
	km := c.Session.Keys
	bindings := []key.Binding{km.Up, km.Down, PeekKey, km.Back, RefreshKey, RangeKey}
	if c.Pane.Source != nil && c.Pane.Source.CanFollow() {
		bindings = append(bindings, FollowKey)
	}
	if paneCanProduce(c.Pane.Kind) {
		bindings = append(bindings, km.Produce)
	}
	if _, ok := c.Pane.Source.(Filterable); ok {
		bindings = append(bindings, FilterKey)
	}
	return bindings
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
	header := []key.Binding{RefreshKey, RangeKey}
	if c.Pane.Source != nil && c.Pane.Source.CanFollow() {
		header = append(header, FollowKey)
	}
	if paneCanProduce(c.Pane.Kind) {
		header = append(header, km.Produce)
	}
	if _, ok := c.Pane.Source.(Filterable); ok {
		header = append(header, FilterKey)
	}
	return keys.HelpLayout{
		Header: header,
		Footer: []key.Binding{km.Up, km.Down, PeekKey, km.Back},
	}
}
