package contexts

// This file owns the alias-rename prompt nested inside the SSO role picker.
// The picker's flow state machine lives in sso_roles.go.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (f *SSORoleFlow) openAliasPrompt(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	idx, ok := f.selectedIndex()
	if !ok {
		return nil
	}
	if f.Rows[idx].Exists {
		h.SetStatus("⚠ existing SSO role credentials cannot be renamed here")
		return nil
	}
	s.Mode = TableModeA1SSOAliasPrompt
	f.RenameIndex = idx
	s.Forms.Rename.SetValue(RenameAliasField, f.Rows[idx].Alias)
	return s.Forms.Rename.Focus(RenameAliasField)
}

func (c *Component) ssoAliasPromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.Rename,
		title:        "Rename SSO Role Alias",
		footer:       "enter save | esc cancel",
		cancelStatus: "SSO role alias rename cancelled",
		// The alias prompt nests inside the account/role picker; esc returns
		// there, not to the table.
		cancelMode: TableModeA1SSSOAccountRoles,
		onCancel:   func() { s.SSORoleFlow.RenameIndex = -1 },
		fields:     []formPromptField{{name: RenameAliasField, label: "Alias"}},
		submit:     func(h Host) tea.Cmd { return c.Table.SSORoleFlow.submitAliasRename(c, h) },
	}
}

func (c *Component) updateA1SSOAliasPrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.ssoAliasPromptSpec())
}

func (f *SSORoleFlow) submitAliasRename(c *Component, h Host) tea.Cmd {
	s := &c.Table
	_ = s
	idx := f.RenameIndex
	if idx < 0 || idx >= len(f.Rows) {
		return nil
	}
	alias := strings.TrimSpace(s.Forms.Rename.Value(RenameAliasField))
	if alias == "" {
		h.SetStatus("⚠ alias is required")
		return nil
	}
	if conflict := CredentialAliasConflict((*h.Config()), alias, ""); conflict != "" {
		h.SetStatus("⚠ credential alias already exists: " + conflict)
		return nil
	}
	for i, row := range f.Rows {
		if i == idx {
			continue
		}
		if alias == strings.TrimSpace(row.Alias) {
			h.SetStatus("⚠ pending SSO role alias already exists: " + alias)
			return nil
		}
	}
	f.Rows[idx].Alias = alias
	s.Mode = TableModeA1SSSOAccountRoles
	f.RenameIndex = -1
	s.Forms.Rename.Blur()
	f.RebuildRows(s)
	h.SetStatus("renamed SSO role alias to " + alias)
	return nil
}
