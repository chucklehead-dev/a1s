package main

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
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
	switch s.mode {
	case contextTableModeAssumeRolePrompt:
		return []key.Binding{m.keys.Select, fieldSwitchHelpBinding, m.keys.Back}
	case contextTableModeResourceCredentialSelect:
		return []key.Binding{m.keys.Up, m.keys.Down, m.keys.Select, rowMarkHelpBinding, rowMarkRangeHelpBinding, rowClearMarksHelpBinding, m.keys.Back}
	case contextTableModeResourceRegionPicker:
		return []key.Binding{m.keys.Up, m.keys.Down, m.keys.Select, rowMarkHelpBinding, rowMarkRangeHelpBinding, rowClearMarksHelpBinding, m.keys.Back}
	case contextTableModeDeletePrompt:
		return []key.Binding{m.keys.Select, m.keys.Back}
	case contextTableModeA1SSSOAccountRoles:
		return []key.Binding{m.keys.Up, m.keys.Down, m.keys.Select, key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")), rowMarkHelpBinding, rowMarkRangeHelpBinding, rowClearMarksHelpBinding, m.keys.Back}
	case contextTableModeA1SSOAliasPrompt:
		return []key.Binding{m.keys.Select, m.keys.Back}
	case contextTableModeSSORegistrationModal:
		return []key.Binding{
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
			key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
			m.keys.Back,
		}
	case contextTableModeRenamePrompt:
		return []key.Binding{m.keys.Select, m.keys.Back}
	case contextTableModeSSOPrompt:
		return []key.Binding{m.keys.Select, fieldSwitchHelpBinding, m.keys.Back}
	case contextTableModeSDKPrompt:
		return []key.Binding{m.keys.Select, fieldSwitchHelpBinding, m.keys.Back}
	case contextTableModeGroupPrompt:
		return []key.Binding{m.keys.Select, m.keys.Back}
	}
	out := []key.Binding{m.keys.Up, m.keys.Down}
	if s.kind == contextTableResources {
		out = append(out, m.keys.Select)
	}
	switch s.kind {
	case contextTableCredentials:
		out = append(out,
			key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "assume")),
			key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sdk")),
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "sso-reg")),
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sso-role")),
			m.keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			rowMarkHelpBinding,
			rowMarkRangeHelpBinding,
			rowClearMarksHelpBinding,
		)
	case contextTableSSO:
		out = append(out,
			key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "new")),
			m.keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
		)
	case contextTableResources:
		out = append(out,
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "region")),
			key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "group")),
			m.keys.Delete,
			key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			rowMarkHelpBinding,
			rowMarkRangeHelpBinding,
			rowClearMarksHelpBinding,
		)
	case contextTableAliases:
		// Read-only table.
	}
	return append(out, m.keys.Back)
}

func (s *contextTableScreen) helpLayout(m *model) helpLayout {
	switch s.mode {
	case contextTableModeResourceCredentialSelect:
		return helpLayout{Footer: contextTableFooter(m, true, false, true)}
	case contextTableModeResourceRegionPicker:
		return helpLayout{Footer: contextTableFooter(m, true, false, true)}
	case contextTableModeA1SSSOAccountRoles:
		return helpLayout{
			Header: []key.Binding{key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename"))},
			Footer: contextTableFooter(m, true, false, true),
		}
	case contextTableModeSSORegistrationModal:
		return helpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "register")),
				key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "authorize")),
			},
			Footer: []key.Binding{m.keys.Back},
		}
	case contextTableModeTable:
		return s.tableHelpLayout(m)
	default:
		b := s.helpBindings(m)
		return helpLayout{Header: headerHelpBindings(b), Footer: b}
	}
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
				m.keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: contextTableFooter(m, false, true, true),
		}
	case contextTableSSO:
		return helpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "new")),
				m.keys.Delete,
				key.NewBinding(key.WithKeys("R"), key.WithHelp("shift+r", "rename")),
			},
			Footer: contextTableFooter(m, false, true, false),
		}
	case contextTableResources:
		return helpLayout{
			Header: []key.Binding{
				key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "region")),
				key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "group")),
				m.keys.Delete,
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
	out := []key.Binding{m.keys.Up, m.keys.Down}
	if selectKey {
		out = append(out, m.keys.Select)
	}
	out = append(out, m.keys.Back)
	if commandKey {
		out = append(out, m.keys.Filter)
	}
	if marks {
		out = append(out, rowMarkHelpBinding, rowMarkRangeHelpBinding, rowClearMarksHelpBinding)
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
