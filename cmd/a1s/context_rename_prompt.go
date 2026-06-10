package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) openRenamePrompt(m *model) tea.Cmd {
	cursor := s.tbl.Cursor()
	if cursor < 0 {
		return nil
	}
	s.renameTarget = config.ScopeRef{}
	s.renameCredID = ""
	current := ""
	switch s.kind {
	case contextTableCredentials:
		if cursor >= len(m.cfg.Credentials) {
			return nil
		}
		credential := m.cfg.Credentials[cursor]
		s.renameCredID = credential.ID
		current = firstNonEmpty(credential.Alias, string(credential.ID))
	case contextTableResources:
		if cursor >= len(s.target) {
			return nil
		}
		s.renameTarget = s.target[cursor]
		current = targetAliasFromConfig(m.cfg, s.renameTarget)
	default:
		return nil
	}
	s.mode = contextTableModeRenamePrompt
	s.forms.rename.SetValue(contextRenameAliasField, current)
	m.status = ""
	return s.forms.rename.Focus(contextRenameAliasField)
}

func (s *contextTableScreen) renamePromptSpec() contextFormPrompt {
	return contextFormPrompt{
		form:         &s.forms.rename,
		title:        "Rename Scope Alias",
		footer:       "enter save | esc cancel",
		cancelStatus: "rename cancelled",
		fields:       []contextFormPromptField{{name: contextRenameAliasField, label: "Alias"}},
		submit:       s.submitRename,
	}
}

func (s *contextTableScreen) updateRenamePrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateFormPrompt(m, msg, s.renamePromptSpec())
}

func (s *contextTableScreen) submitRename(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.rename.Value(contextRenameAliasField))
	if alias == "" {
		m.status = "⚠ alias is required"
		return nil
	}
	var mutate func(cfg *config.Config)
	switch {
	case s.renameCredID != "":
		if conflict := credentialAliasConflict(m.cfg, alias, s.renameCredID); conflict != "" {
			m.status = "⚠ credential alias already exists: " + conflict
			return nil
		}
		mutate = func(cfg *config.Config) {
			for i := range cfg.Credentials {
				if cfg.Credentials[i].ID == s.renameCredID {
					cfg.Credentials[i].Alias = alias
					break
				}
			}
		}
	case s.renameTarget.Complete():
		if conflict := targetAliasConflict(m.cfg, alias, s.renameTarget); conflict != "" {
			m.status = "⚠ scope alias already exists: " + conflict
			return nil
		}
		mutate = func(cfg *config.Config) { renameTargetAlias(cfg, s.renameTarget, alias) }
	default:
		return nil
	}
	// applyConfigMutation restores the snapshot on validation failure — the
	// rename previously left the new alias in m.cfg when ScopeIndex rejected
	// it, to be silently persisted by the next successful flow.
	if issues := m.applyConfigMutation(mutate); len(issues) > 0 {
		m.status = "⚠ could not rename alias: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	kind := s.kind
	s.mode = contextTableModeTable
	s.forms.rename.Blur()
	_ = s.open(m, kind)
	m.status = "renamed alias to " + alias
	return nil
}
