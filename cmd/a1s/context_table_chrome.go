package main

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
)

func (s *contextTableScreen) emptyMessage() string {
	switch s.kind {
	case contextTableCredentials:
		return "no credentials configured"
	case contextTableSSO:
		return "no SSO registration credentials configured"
	case contextTableResources:
		return "no region or group scopes configured"
	case contextTableAliases:
		return "no resource type aliases configured"
	default:
		return "no credentials or scopes configured"
	}
}

func (s *contextTableScreen) title() string {
	switch s.kind {
	case contextTableCredentials:
		return "credentials"
	case contextTableResources:
		return "scope"
	case contextTableAliases:
		return "aliases"
	case contextTableSSO:
		return "sso"
	default:
		return "table"
	}
}

func (s *contextTableScreen) displayTitle() string {
	return tableTitleWithCount(s.title(), "", len(s.baseRows))
}

func (s *contextTableScreen) helpBindings(m *model) []key.Binding {
	if e, ok := contextModeRegistry[s.mode]; ok {
		return e.helpBindings(s, m)
	}
	return s.tableModeHelpBindings(m)
}

// tableModeHelpBindings is the base table's help: per-kind creation verbs plus
// movement and marks.
func (s *contextTableScreen) tableModeHelpBindings(m *model) []key.Binding {
	out := []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down}
	if s.kind == contextTableResources {
		out = append(out, m.browse.Session.Keys.Select)
	}
	switch s.kind {
	case contextTableCredentials:
		out = append(out,
			key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "assume")),
			key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sdk")),
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "sso-reg")),
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sso-role")),
			m.browse.Session.Keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			appkeys.RowMark,
			appkeys.RowMarkRange,
			appkeys.RowClearMarks,
		)
	case contextTableSSO:
		out = append(out,
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "new")),
			m.browse.Session.Keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
		)
	case contextTableResources:
		out = append(out,
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "region")),
			key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "group")),
			m.browse.Session.Keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			appkeys.RowMark,
			appkeys.RowMarkRange,
			appkeys.RowClearMarks,
		)
	case contextTableAliases:
		// Read-only table.
	}
	return append(out, m.browse.Session.Keys.Back)
}

func (s *contextTableScreen) helpLayout(m *model) helpLayout {
	e, ok := contextModeRegistry[s.mode]
	if !ok {
		return s.tableHelpLayout(m)
	}
	if e.helpLayout != nil {
		return e.helpLayout(s, m)
	}
	b := s.helpBindings(m)
	return helpLayout{Header: headerHelpBindings(b), Footer: b}
}

func (s *contextTableScreen) tableHelpLayout(m *model) helpLayout {
	switch s.kind {
	case contextTableCredentials:
		return helpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "assume")),
				key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sdk")),
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "sso-reg")),
				key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sso-role")),
				m.browse.Session.Keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: contextTableFooter(m, false, true, true),
		}
	case contextTableSSO:
		return helpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "new")),
				m.browse.Session.Keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: contextTableFooter(m, false, true, false),
		}
	case contextTableResources:
		return helpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "region")),
				key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "group")),
				m.browse.Session.Keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: contextTableFooter(m, true, true, true),
		}
	case contextTableAliases:
		return helpLayout{Footer: contextTableFooter(m, false, true, false)}
	default:
		return helpLayout{Footer: contextTableFooter(m, false, true, false)}
	}
}

func contextTableFooter(m *model, selectKey, commandKey, marks bool) []key.Binding {
	out := []key.Binding{m.browse.Session.Keys.Up, m.browse.Session.Keys.Down}
	if selectKey {
		out = append(out, m.browse.Session.Keys.Select)
	}
	out = append(out, m.browse.Session.Keys.Back)
	if commandKey {
		out = append(out, m.browse.Session.Keys.Filter)
	}
	if marks {
		out = append(out, appkeys.RowMark, appkeys.RowMarkRange, appkeys.RowClearMarks)
	}
	return out
}

func (s *contextTableScreen) columns() []table.Column {
	w := s.w
	if w <= 0 {
		w = 100
	}
	switch s.kind {
	case contextTableCredentials:
		cols := contextColumns(w, []columnSpec{
			{Title: "Alias", Width: fitColumnWidth("Alias", s.baseRows, 0, 8, 28)},
			{Title: "Provider", Width: 16},
			{Title: "Parent", Width: 18},
			{Title: "Details", FlexMin: 24},
		})
		if s.showMarkColumn() {
			return append([]table.Column{{Title: "", Width: 1}}, cols...)
		}
		return cols
	case contextTableSSO:
		return contextColumns(w, []columnSpec{
			{Title: "Alias", Width: 18},
			{Title: "ID", Width: 16},
			{Title: "Region", Width: 14},
			{Title: "Credentials", Width: 14},
			{Title: "Start URL", FlexMin: 24},
		})
	case contextTableAliases:
		return contextColumns(w, []columnSpec{
			{Title: "Resource Type", FlexMin: 32},
			{Title: "Aliases", FlexMin: 24},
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

type columnSpec struct {
	Title   string
	Width   int
	FlexMin int
}

func (s *contextTableScreen) resCredentialColumns() []table.Column {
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

func (s *contextTableScreen) resRegionColumns() []table.Column {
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
	fixed := 0
	flex := -1
	for i, spec := range specs {
		if spec.FlexMin > 0 {
			flex = i
			fixed += spec.FlexMin
			continue
		}
		fixed += spec.Width
	}
	if flex >= 0 {
		extra := width - fixed
		if extra > 0 {
			specs[flex].FlexMin += extra
		}
	}
	out := make([]table.Column, len(specs))
	for i, spec := range specs {
		w := spec.Width
		if spec.FlexMin > 0 {
			w = spec.FlexMin
		}
		out[i] = table.Column{Title: spec.Title, Width: w}
	}
	return out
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

func (s *contextTableScreen) resCredentialAliasWidth() int {
	return fitColumnWidth("Alias", s.regionFlow.credentialRows, 0, 8, 28)
}

func (s *contextTableScreen) scopeAliasWidth(width int) int {
	const requiredScopeColumns = 9 + 14 + 14 + 24
	maxWidth := width - requiredScopeColumns
	if maxWidth < 8 {
		maxWidth = 8
	}
	return fitColumnWidth("Alias", s.baseRows, 0, 8, maxWidth)
}
