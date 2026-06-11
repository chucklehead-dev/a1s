package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/awserror"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
)

// groupedErrorsScreen is a read-only overlay listing every RegionScope page
// failure accumulated during the current grouped browse operation.
type groupedErrorsScreen struct {
	tbl           table.Model
	rows          []table.Row
	width, height int
}

func newGroupedErrorsScreen() groupedErrorsScreen {
	return groupedErrorsScreen{tbl: table.New(table.WithFocused(true), table.WithStyles(theme.TableStyles()))}
}

func (s *groupedErrorsScreen) open(m *model) tea.Cmd {
	s.rows = groupedErrorRows(m)
	s.tbl.SetRows(nil)
	s.tbl.SetColumns(s.columns())
	s.tbl.SetRows(s.rows)
	s.tbl.SetCursor(0)
	return nil
}

func (s *groupedErrorsScreen) setSize(w, h int) {
	s.width = w
	s.height = h
	s.tbl.SetWidth(w)
	if h < 1 {
		h = 1
	}
	s.tbl.SetHeight(h)
	s.tbl.SetColumns(s.columns())
}

func (s *groupedErrorsScreen) columns() []table.Column {
	w := s.width
	if w <= 0 {
		w = 100
	}
	fixed := 14 + 16 + 12 + 24 + 19
	reason := w - fixed
	if reason < 20 {
		reason = 20
	}
	return []table.Column{
		{Title: "Group", Width: 14},
		{Title: "Scope", Width: 16},
		{Title: "Region", Width: 12},
		{Title: "Type", Width: 24},
		{Title: "Reason", Width: reason},
		{Title: "Occurred", Width: 19},
	}
}

func groupedErrorRows(m *model) []table.Row {
	if m == nil {
		return nil
	}
	rows := make([]table.Row, 0, len(m.groupBrowse.listingErrors))
	for _, err := range m.groupBrowse.listingErrors {
		contextAlias := err.Alias
		if strings.TrimSpace(contextAlias) == "" {
			contextAlias = string(err.RegionScopeID)
		}
		rows = append(rows, table.Row{
			groupAliasForError(m, err),
			contextAlias,
			err.Region,
			err.ResourceType,
			listingErrorReason(err.Err),
			formatListingErrorTime(err.OccurredAt),
		})
	}
	return rows
}

func groupAliasForError(m *model, err listingError) string {
	if err.GroupScopeID == "" {
		return ""
	}
	if err.GroupScopeID == m.activeGroupScopeID {
		return m.groupAlias()
	}
	if group, ok := m.contexts.Index.GroupScopes[err.GroupScopeID]; ok {
		if strings.TrimSpace(group.Alias) != "" {
			return group.Alias
		}
	}
	return string(err.GroupScopeID)
}

func listingErrorReason(err error) string {
	if err == nil {
		return ""
	}
	return strings.ReplaceAll(awserror.Format(err), "\n", " ")
}

func formatListingErrorTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

func (s *groupedErrorsScreen) update(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "esc":
			return m.goBack()
		}
	}
	var cmd tea.Cmd
	s.tbl, cmd = s.tbl.Update(msg)
	return cmd
}

func (s *groupedErrorsScreen) view(m *model) string {
	if len(s.rows) == 0 {
		return m.styles.Dim.Render("no grouped listing errors")
	}
	return s.tbl.View()
}

func (s *groupedErrorsScreen) helpBindings(m *model) []key.Binding {
	return []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down, m.browse.Session.Keys.Back}
}
