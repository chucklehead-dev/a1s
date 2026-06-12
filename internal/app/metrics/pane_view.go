package metrics

// Pane rendering: size propagation, the header line, the 2×2 chart grid, and
// help bindings. The pane's state machine stays in screen_pane.go. Rendering
// delegates to the app-effect-free internal/tui/chart wrapper, so the pane is
// a pure function of its loaded state.

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/tui/chart"
)

func (s *PaneScreen) SetSize(w, h int) {
	s.width = w
	s.height = h
}

// chartStyles maps the app theme onto the chart wrapper's plain style set.
func chartStyles(st theme.Styles) chart.Styles {
	return chart.Styles{
		Label:   st.Accent,
		Spark:   st.Accent,
		Dim:     st.Dim,
		Current: st.HeaderValue,
	}
}

// cells projects the resolved charts onto the chart wrapper's input shape.
func (s *PaneScreen) cells() []chart.Cell {
	cells := make([]chart.Cell, 0, len(s.Charts))
	for _, c := range s.Charts {
		cells = append(cells, chart.Cell{Label: c.Label, Values: c.Values, Loaded: c.Loaded})
	}
	return cells
}

// headerLine summarizes the pane state: type, target, range, the view segment
// (when a type has more than one view), and load state. Pure function of screen
// state.
func (s *PaneScreen) headerLine(styles theme.Styles) string {
	label := fmt.Sprintf("metrics(%s)[%s]", s.Target, s.Range().Label)
	state := ""
	if len(s.Views) > 1 {
		state += fmt.Sprintf("view:%s (%d/%d) · ", s.view().Name, s.ViewIx+1, len(s.Views))
	}
	state += fmt.Sprintf("%d charts", len(s.Charts))
	if s.Loading {
		state += " · loading…"
	}
	if len(s.Dropped) > 0 {
		state += " · " + fmt.Sprintf("%d not derivable", len(s.Dropped))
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
	head := s.headerLine(styles)
	if s.Err != "" {
		return lipgloss.JoinVertical(lipgloss.Left,
			head,
			styles.Err.Render("⚠ could not load metrics:\n\n"+s.Err))
	}
	bodyH := s.height - 1
	if bodyH < 1 {
		bodyH = 1
	}
	w := s.width
	if w < 1 {
		w = 1
	}
	var body string
	if len(s.Charts) == 0 {
		// Every preset's dimensions failed to derive from this identifier.
		msg := "no metrics available for this resource"
		if len(s.Dropped) > 0 {
			msg += " (" + strings.Join(s.Dropped, ", ") + ")"
		}
		body = styles.Dim.Render(msg)
	} else {
		body = chart.Grid(s.cells(), w, bodyH, chartStyles(styles))
	}
	return lipgloss.JoinVertical(lipgloss.Left, head, body)
}

// PaneHelpBindings is the pane's live binding set in footer display order. The
// view-cycle hint appears only when the pane holds more than one view.
func (c *Component) PaneHelpBindings() []key.Binding {
	km := c.Session.Keys
	bindings := []key.Binding{km.Back, RefreshKey, RangeKey}
	if len(c.Pane.Views) > 1 {
		bindings = append(bindings, CycleViewKey)
	}
	return bindings
}

// PaneHelpLayout splits pane help into header actions and footer navigation.
// The view-cycle hint joins the header actions only with more than one view.
func (c *Component) PaneHelpLayout() keys.HelpLayout {
	km := c.Session.Keys
	header := []key.Binding{RefreshKey, RangeKey}
	if len(c.Pane.Views) > 1 {
		header = append(header, CycleViewKey)
	}
	return keys.HelpLayout{
		Header: header,
		Footer: []key.Binding{km.Back},
	}
}
