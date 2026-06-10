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

func (s *contextTableScreen) updateRenamePrompt(m *model, msg tea.Msg) tea.Cmd {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "enter":
			return s.submitRename(m)
		case "esc":
			s.mode = contextTableModeTable
			s.forms.rename.Blur()
			m.status = "rename cancelled"
			return nil
		}
	}
	return s.forms.rename.Update(msg)
}

func (s *contextTableScreen) renamePromptView() string {
	return strings.Join([]string{
		accentStyle.Render("Rename Scope Alias"),
		"",
		dimStyle.Render("Alias"),
		s.forms.rename.InputView(contextRenameAliasField),
		"",
		dimStyle.Render("enter save | esc cancel"),
	}, "\n")
}

func (s *contextTableScreen) submitRename(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.rename.Value(contextRenameAliasField))
	if alias == "" {
		m.status = "⚠ alias is required"
		return nil
	}
	switch {
	case s.renameCredID != "":
		if conflict := credentialAliasConflict(m.cfg, alias, s.renameCredID); conflict != "" {
			m.status = "⚠ credential alias already exists: " + conflict
			return nil
		}
		for i := range m.cfg.Credentials {
			if m.cfg.Credentials[i].ID == s.renameCredID {
				m.cfg.Credentials[i].Alias = alias
				break
			}
		}
	case s.renameTarget.Complete():
		if conflict := targetAliasConflict(m.cfg, alias, s.renameTarget); conflict != "" {
			m.status = "⚠ scope alias already exists: " + conflict
			return nil
		}
		renameTargetAlias(&m.cfg, s.renameTarget, alias)
	default:
		return nil
	}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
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
