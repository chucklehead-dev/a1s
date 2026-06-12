package contexts

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// init registers the alias table modes. Kept in prompt_alias.go (not in
// modes.go's init) so the modes.go init stays under the 150-line funlen limit.
func init() {
	RegisterMode(TableModeAliasEditPrompt, ModeEntry{
		Update: (*Component).updateAliasEditPrompt,
		PromptView: func(c *Component, _ Host) string {
			return c.formPromptView(c.aliasEditPromptSpec())
		},
		HelpBindings: func(c *Component, _ Host) []key.Binding {
			return []key.Binding{c.Session.Keys.Select, appkeys.FieldSwitch, c.Session.Keys.Back}
		},
		TextEntry: func(c *Component) bool { return c.Table.Forms.Alias.AnyFocused() },
	})
	RegisterMode(TableModeAliasDeleteConfirm, ModeEntry{
		Update: (*Component).updateAliasDeleteConfirm,
		PromptView: func(c *Component, _ Host) string {
			return c.aliasDeleteConfirmView()
		},
		HelpBindings: func(c *Component, _ Host) []key.Binding {
			return []key.Binding{c.Session.Keys.Select, c.Session.Keys.Back}
		},
	})
}

// openAliasEditPrompt opens the alias edit/add prompt.
// When alias is non-empty the prompt is pre-filled for editing that alias.
// When alias is empty the prompt opens blank for adding a new alias.
func (c *Component) openAliasEditPrompt(h Host) tea.Cmd {
	s := &c.Table
	if s.Kind != TableAliases {
		return nil
	}
	cursor := s.Tbl.Cursor()

	// Determine whether we are editing an existing row or adding a new one.
	existingAlias := aliasAtRow(s.BaseRows, cursor)
	existingType := typeAtRow(s.BaseRows, cursor)

	// '+' can be pressed on any row (including empty table) — treat that as
	// "add new" by passing empty ownerAlias explicitly.
	// openAliasAddPrompt and openAliasEditExisting are unified here; the
	// caller distinguishes via the key that was pressed:
	// enter/e → edit existing (existingAlias must be non-empty)
	// + → add new (always blank)
	s.AliasEdit = existingAlias
	s.Mode = TableModeAliasEditPrompt
	s.Forms.Alias.Blur()
	s.Forms.Alias.SetValue(AliasTokenField, existingAlias)
	s.Forms.Alias.SetValue(AliasTypeField, existingType)
	h.SetStatus("")
	return s.Forms.Alias.Focus(AliasTokenField)
}

// openAliasAddPrompt opens a blank alias add prompt.
func (c *Component) openAliasAddPrompt(h Host) tea.Cmd {
	s := &c.Table
	if s.Kind != TableAliases {
		return nil
	}
	s.AliasEdit = "" // empty = new alias
	s.Mode = TableModeAliasEditPrompt
	s.Forms.Alias.Blur()
	s.Forms.Alias.SetValue(AliasTokenField, "")
	s.Forms.Alias.SetValue(AliasTypeField, "")
	h.SetStatus("")
	return s.Forms.Alias.Focus(AliasTokenField)
}

func (c *Component) aliasEditPromptSpec() formPrompt {
	s := &c.Table
	title := "Edit Alias"
	if s.AliasEdit == "" {
		title = "Add Alias"
	}
	return formPrompt{
		form:         &s.Forms.Alias,
		title:        title,
		footer:       "tab switch | enter save | esc cancel",
		cancelStatus: "alias edit cancelled",
		fields: []formPromptField{
			{name: AliasTokenField, label: "Alias"},
			{name: AliasTypeField, label: "Resource Type"},
		},
		submit: c.submitAliasEdit,
	}
}

func (c *Component) updateAliasEditPrompt(h Host, msg tea.Msg) tea.Cmd {
	return c.updateFormPrompt(h, msg, c.aliasEditPromptSpec())
}

func (c *Component) submitAliasEdit(h Host) tea.Cmd {
	s := &c.Table
	alias := strings.TrimSpace(s.Forms.Alias.Value(AliasTokenField))
	typeName := strings.TrimSpace(s.Forms.Alias.Value(AliasTypeField))
	ownerAlias := s.AliasEdit

	if errMsg := ValidateResourceTypeAlias(alias, typeName, ownerAlias, c.Session.ReservedAliases, c.Index); errMsg != "" {
		h.SetStatus(errMsg)
		return nil
	}

	oldAlias := ownerAlias // the key we may need to remove
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		if cfg.ResourceTypeAliases == nil {
			cfg.ResourceTypeAliases = make(map[string]string)
		}
		// When editing an existing alias (rename or re-type): remove the old
		// key first so there is no stale entry when the token changes.
		if oldAlias != "" && oldAlias != alias {
			delete(cfg.ResourceTypeAliases, oldAlias)
		}
		cfg.ResourceTypeAliases[alias] = typeName
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not save alias: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()

	s.Mode = TableModeTable
	s.AliasEdit = ""
	s.Forms.Alias.Blur()
	_ = c.open(h, TableAliases)
	if oldAlias == "" {
		h.SetStatus("added alias " + alias + " → " + typeName)
	} else {
		h.SetStatus("updated alias " + alias + " → " + typeName)
	}
	return nil
}

// openAliasDeleteConfirm opens the delete-confirm prompt for the alias at the
// current cursor row. Ignored when the table is empty.
func (c *Component) openAliasDeleteConfirm(h Host) tea.Cmd {
	s := &c.Table
	if s.Kind != TableAliases {
		return nil
	}
	cursor := s.Tbl.Cursor()
	alias := aliasAtRow(s.BaseRows, cursor)
	if alias == "" {
		return nil
	}
	s.AliasEdit = alias
	s.Mode = TableModeAliasDeleteConfirm
	h.SetStatus("")
	return nil
}

func (c *Component) updateAliasDeleteConfirm(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return c.submitAliasDelete(h)
		case "esc":
			s.Mode = TableModeTable
			s.AliasEdit = ""
			h.SetStatus("alias deletion cancelled")
			return nil
		}
	}
	return nil
}

func (c *Component) aliasDeleteConfirmView() string {
	s := &c.Table
	lines := []string{
		c.Session.Styles.Err.Render("⚠ Remove Alias"),
		"",
		"Remove the alias \"" + s.AliasEdit + "\"?",
		"",
		c.Session.Styles.Dim.Render("enter remove | esc cancel"),
	}
	return strings.Join(lines, "\n")
}

func (c *Component) submitAliasDelete(h Host) tea.Cmd {
	s := &c.Table
	alias := s.AliasEdit
	if alias == "" {
		return nil
	}
	if issues := h.ApplyConfigMutation(func(cfg *config.Config) {
		delete(cfg.ResourceTypeAliases, alias)
	}); len(issues) > 0 {
		h.SetStatus("⚠ could not remove alias: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	s.Mode = TableModeTable
	s.AliasEdit = ""
	_ = c.open(h, TableAliases)
	h.SetStatus("removed alias " + alias)
	return nil
}
