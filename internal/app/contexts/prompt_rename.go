package contexts

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (c *Component) openRenamePrompt(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	cursor := s.Tbl.Cursor()
	if cursor < 0 {
		return nil
	}
	s.RenameTarget = config.ScopeRef{}
	s.RenameCredID = ""
	current := ""
	switch s.Kind {
	case TableCredentials:
		if cursor >= len(h.Config().Credentials) {
			return nil
		}
		credential := h.Config().Credentials[cursor]
		s.RenameCredID = credential.ID
		current = firstNonEmpty(credential.Alias, string(credential.ID))
	case TableResources:
		if cursor >= len(s.Target) {
			return nil
		}
		s.RenameTarget = s.Target[cursor]
		current = TargetAliasFromConfig((*h.Config()), s.RenameTarget)
	default:
		return nil
	}
	s.Mode = TableModeRenamePrompt
	s.Forms.Rename.SetValue(RenameAliasField, current)
	h.SetStatus("")
	return s.Forms.Rename.Focus(RenameAliasField)
}

func (c *Component) renamePromptSpec() formPrompt {
	s := &c.Table
	_ = s
	return formPrompt{
		form:         &s.Forms.Rename,
		title:        "Rename Scope Alias",
		footer:       "enter save | esc cancel",
		cancelStatus: "rename cancelled",
		fields:       []formPromptField{{name: RenameAliasField, label: "Alias"}},
		submit:       c.submitRename,
	}
}

func (c *Component) updateRenamePrompt(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Table
	_ = s
	return c.updateFormPrompt(h, msg, c.renamePromptSpec())
}

func (c *Component) submitRename(h Host) tea.Cmd {
	s := &c.Table
	_ = s
	alias := strings.TrimSpace(s.Forms.Rename.Value(RenameAliasField))
	if alias == "" {
		h.SetStatus("⚠ alias is required")
		return nil
	}
	var mutate func(cfg *config.Config)
	switch {
	case s.RenameCredID != "":
		if conflict := CredentialAliasConflict((*h.Config()), alias, s.RenameCredID); conflict != "" {
			h.SetStatus("⚠ credential alias already exists: " + conflict)
			return nil
		}
		mutate = func(cfg *config.Config) {
			for i := range cfg.Credentials {
				if cfg.Credentials[i].ID == s.RenameCredID {
					cfg.Credentials[i].Alias = alias
					break
				}
			}
		}
	case s.RenameTarget.Complete():
		if conflict := TargetAliasConflict((*h.Config()), alias, s.RenameTarget); conflict != "" {
			h.SetStatus("⚠ scope alias already exists: " + conflict)
			return nil
		}
		mutate = func(cfg *config.Config) { RenameTargetAlias(cfg, s.RenameTarget, alias) }
	default:
		return nil
	}
	// applyConfigMutation restores the snapshot on validation failure — the
	// rename previously left the new alias in (*h.Config()) when ScopeIndex rejected
	// it, to be silently persisted by the next successful flow.
	if issues := h.ApplyConfigMutation(mutate); len(issues) > 0 {
		h.SetStatus("⚠ could not rename alias: " + strings.Join(issues, "; "))
		return nil
	}
	h.PersistConfig()
	kind := s.Kind
	s.Mode = TableModeTable
	s.Forms.Rename.Blur()
	_ = c.open(h, kind)
	h.SetStatus("renamed alias to " + alias)
	return nil
}
