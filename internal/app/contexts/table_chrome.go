package contexts

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/tui/tableview"
)

func (s *TableScreen) emptyMessage() string {
	switch s.Kind {
	case TableCredentials:
		return "no credentials configured"
	case TableSSO:
		return "no SSO registration credentials configured"
	case TableResources:
		return "no region or group scopes configured"
	case TableAliases:
		return "no resource type aliases configured"
	default:
		return "no credentials or scopes configured"
	}
}

// Title is the table's breadcrumb name; RowCount its row total. The shell
// composes them app-side (tableTitleWithCount).
func (s *TableScreen) Title() string { return s.title() }

// RowCount reports the unfiltered row total for the title count.
func (s *TableScreen) RowCount() int { return len(s.BaseRows) }

func (s *TableScreen) title() string {
	switch s.Kind {
	case TableCredentials:
		return "credentials"
	case TableResources:
		return "scope"
	case TableAliases:
		return "aliases"
	case TableSSO:
		return "sso"
	default:
		return "table"
	}
}

// TableHelpBindings is the table screen's live key help (mode-aware).
func (c *Component) TableHelpBindings(h Host) []key.Binding {
	s := &c.Table
	_ = s
	if e, ok := modeRegistry[s.Mode]; ok {
		return e.HelpBindings(c, h)
	}
	return c.tableModeHelpBindings(h)
}

// tableModeHelpBindings is the base table's help: per-kind creation verbs plus
// movement and marks.
func (c *Component) tableModeHelpBindings(h Host) []key.Binding {
	s := &c.Table
	_ = s
	out := []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down}
	if s.Kind == TableResources {
		out = append(out, c.Session.Keys.Select)
	}
	switch s.Kind {
	case TableCredentials:
		out = append(out,
			key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "assume")),
			key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sdk")),
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "sso-reg")),
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sso-role")),
			c.Session.Keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			appkeys.RowMark,
			appkeys.RowMarkRange,
			appkeys.RowClearMarks,
		)
	case TableSSO:
		out = append(out,
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "new")),
			c.Session.Keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
		)
	case TableResources:
		out = append(out,
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "region")),
			key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "group")),
			c.Session.Keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			appkeys.RowMark,
			appkeys.RowMarkRange,
			appkeys.RowClearMarks,
		)
	case TableAliases:
		out = append(out,
			key.NewBinding(key.WithKeys("+"), key.WithHelp("+", "add alias")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "edit")),
			c.Session.Keys.Delete,
		)
	}
	return append(out, c.Session.Keys.Back)
}

// TableHelpLayout is the table screen's help layout (mode-aware).
func (c *Component) TableHelpLayout(h Host) appkeys.HelpLayout {
	e, ok := modeRegistry[c.Table.Mode]
	if !ok {
		return c.tableHelpLayout(h)
	}
	if e.HelpLayout != nil {
		return e.HelpLayout(c, h)
	}
	b := c.TableHelpBindings(h)
	return appkeys.HelpLayout{Header: headerHelpBindings(b), Footer: b}
}

func (c *Component) tableHelpLayout(h Host) appkeys.HelpLayout {
	s := &c.Table
	_ = s
	switch s.Kind {
	case TableCredentials:
		return appkeys.HelpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "assume")),
				key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sdk")),
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "sso-reg")),
				key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sso-role")),
				c.Session.Keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: tableFooter(c, false, true, true),
		}
	case TableSSO:
		return appkeys.HelpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "new")),
				c.Session.Keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: tableFooter(c, false, true, false),
		}
	case TableResources:
		return appkeys.HelpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "region")),
				key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "group")),
				c.Session.Keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: tableFooter(c, true, true, true),
		}
	case TableAliases:
		return appkeys.HelpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("+"), key.WithHelp("+", "add alias")),
				key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "edit")),
				c.Session.Keys.Delete,
			},
			Footer: tableFooter(c, false, true, false),
		}
	default:
		return appkeys.HelpLayout{Footer: tableFooter(c, false, true, false)}
	}
}

func tableFooter(c *Component, selectKey, commandKey, marks bool) []key.Binding {
	out := []key.Binding{c.Session.Keys.Up, c.Session.Keys.Down}
	if selectKey {
		out = append(out, c.Session.Keys.Select)
	}
	out = append(out, c.Session.Keys.Back)
	if commandKey {
		out = append(out, c.Session.Keys.Filter)
	}
	if marks {
		out = append(out, appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks)
	}
	return out
}

// Columns is the table's active column layout (layout tests read it).
func (s *TableScreen) Columns() []table.Column { return s.columns() }

func (s *TableScreen) columns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	switch s.Kind {
	case TableCredentials:
		cols := contextColumns(w, []columnSpec{
			{Title: "Alias", Width: fitColumnWidth("Alias", s.BaseRows, 0, 8, 28)},
			{Title: "Provider", Width: 16},
			{Title: "Parent", Width: 18},
			{Title: "Details", FlexMin: 24},
		})
		if s.showMarkColumn() {
			return append([]table.Column{{Title: "", Width: 1}}, cols...)
		}
		return cols
	case TableSSO:
		return contextColumns(w, []columnSpec{
			{Title: "Alias", Width: 18},
			{Title: "ID", Width: 16},
			{Title: "Region", Width: 14},
			{Title: "Credentials", Width: 14},
			{Title: "Start URL", FlexMin: 24},
		})
	case TableAliases:
		return contextColumns(w, []columnSpec{
			{Title: "Alias", FlexMin: 24},
			{Title: "Resource Type", FlexMin: 32},
		})
	default:
		tableW := w
		if s.showMarkColumn() {
			tableW--
			if tableW < 1 {
				tableW = 1
			}
		}
		cols := contextColumns(tableW, []columnSpec{
			{Title: "Alias", Width: s.scopeAliasWidth(tableW)},
			{Title: "Kind", Width: 9},
			{Title: "AccountID", Width: 14},
			{Title: "Region", Width: 14},
			{Title: "Credential", FlexMin: 24},
		})
		if s.showMarkColumn() {
			return append([]table.Column{{Title: "", Width: 1}}, cols...)
		}
		return cols
	}
}

// columnSpec/contextColumns alias the generic flex layout in
// internal/tui/tableview.
type columnSpec = tableview.ColumnSpec

func (s *TableScreen) resCredentialColumns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	return contextColumns(w, []columnSpec{
		{Title: "", Width: 1},
		{Title: "Alias", Width: s.resCredentialAliasWidth()},
		{Title: "Parent", Width: 18},
		{Title: "Provider", Width: 13},
		{Title: "Details", FlexMin: 24},
	})
}

func (s *TableScreen) resRegionColumns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	return contextColumns(w, []columnSpec{
		{Title: "", Width: 1},
		{Title: "Region", FlexMin: 18},
	})
}

func contextColumns(width int, specs []columnSpec) []table.Column {
	return tableview.FlexColumns(width, specs)
}

func fitColumnWidth(title string, rows []table.Row, index, minWidth, maxWidth int) int {
	width := lipgloss.Width(title) + 1
	for _, row := range rows {
		if index < 0 || index >= len(row) {
			continue
		}
		if w := lipgloss.Width(row[index]) + 1; w > width {
			width = w
		}
	}
	if width < minWidth {
		width = minWidth
	}
	if maxWidth > 0 && width > maxWidth {
		width = maxWidth
	}
	return width
}

func (s *TableScreen) resCredentialAliasWidth() int {
	return fitColumnWidth("Alias", s.RegionFlow.CredentialRows, 0, 8, 28)
}

func (s *TableScreen) scopeAliasWidth(width int) int {
	const requiredScopeColumns = 9 + 14 + 14 + 24
	maxWidth := width - requiredScopeColumns
	if maxWidth < 8 {
		maxWidth = 8
	}
	return fitColumnWidth("Alias", s.BaseRows, 0, 8, maxWidth)
}

// TableActivityText is the table's right-aligned activity line (the shell's
// status bar reads it directly — the cross-cluster status tap).
func (c *Component) TableActivityText() string {
	if e, ok := modeRegistry[c.Table.Mode]; ok && e.LoadingStatus != nil {
		return e.LoadingStatus(c)
	}
	return ""
}

func (c *Component) ssoRolesLoadingStatus() string {
	s := &c.Table
	if !s.SSORoleFlow.Load.Active() {
		return ""
	}
	status := s.SSORoleFlow.Load.Summary("SSO roles")
	accountsKnown := s.SSORoleFlow.AccountsKnown
	accountsDone := s.SSORoleFlow.AccountsDone
	if accountsDone > accountsKnown {
		accountsDone = accountsKnown
	}
	if accountsKnown > 0 {
		status += fmt.Sprintf(", accounts %d/%d", accountsDone, accountsKnown)
	}
	if len(s.SSORoleFlow.Rows) > 0 {
		status += fmt.Sprintf(", %d rows", len(s.SSORoleFlow.Rows))
	}
	return status
}

func (c *Component) regionPickerLoadingStatus() string {
	s := &c.Table
	if !s.RegionFlow.Load.Active() {
		return ""
	}
	status := s.RegionFlow.Load.Summary("regions")
	if len(s.RegionFlow.Regions) > 0 {
		status += fmt.Sprintf(", %d regions", len(s.RegionFlow.Regions))
	}
	return status
}

func headerHelpBindings(bindings []key.Binding) []key.Binding {
	out := make([]key.Binding, 0, len(bindings))
	for _, b := range bindings {
		h := b.Help()
		if h.Key == "" || h.Desc == "" || headerActionSkipped(h.Desc) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// headerActionSkipped mirrors the app's header-help filter: navigation verbs
// stay in the footer.
func headerActionSkipped(desc string) bool {
	switch desc {
	case "up", "down", "select", "back", "quit", "help", "command", "mark", "range", "clear marks", "filter", "move up", "move down", "scroll":
		return true
	default:
		return false
	}
}
