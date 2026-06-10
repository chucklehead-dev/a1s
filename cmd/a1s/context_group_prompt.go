package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) groupPromptSpec() contextFormPrompt {
	return contextFormPrompt{
		form:         &s.forms.group,
		title:        "Create Group Scope",
		footer:       "enter create | esc cancel",
		cancelStatus: "group creation cancelled",
		onCancel:     func() { s.groupIDs = nil },
		fields:       []contextFormPromptField{{name: contextGroupAliasField, label: "Alias"}},
		submit:       s.submitGroup,
	}
}

func (s *contextTableScreen) updateGroupPrompt(m *model, msg tea.Msg) tea.Cmd {
	return s.updateFormPrompt(m, msg, s.groupPromptSpec())
}

func (s *contextTableScreen) openGroupPrompt(m *model) tea.Cmd {
	ids := s.selectedRegionScopeIDs()
	if len(ids) == 0 {
		m.status = "⚠ mark or select region scopes to group"
		return nil
	}
	if len(m.contextIssues) > 0 {
		m.status = "⚠ fix scope config before creating groups"
		return nil
	}
	s.mode = contextTableModeGroupPrompt
	s.groupIDs = ids
	s.forms.group.SetValue(contextGroupAliasField, "")
	m.status = ""
	return s.forms.group.Focus(contextGroupAliasField)
}

func (s *contextTableScreen) groupPromptView(m *model) string {
	return strings.Join([]string{
		accentStyle.Render("Create Group Scope"),
		"",
		dimStyle.Render("Members"),
		strings.Join(resourceContextAliases(m, s.groupIDs), ", "),
		"",
		dimStyle.Render("Alias"),
		s.forms.group.InputView(contextGroupAliasField),
		"",
		dimStyle.Render("enter create | esc cancel"),
	}, "\n")
}

func (s *contextTableScreen) selectedRegionScopeIDs() []config.RegionScopeID {
	if s.kind != contextTableResources {
		return nil
	}
	if s.marks.Count() > 0 {
		ids := make([]config.RegionScopeID, 0, s.marks.Count())
		for _, ref := range s.target {
			if !s.marks.Marked(ref) {
				continue
			}
			if ref.Kind == config.ScopeKindRegion {
				ids = append(ids, config.RegionScopeID(ref.ID))
			}
		}
		return ids
	}
	cursor := s.tbl.Cursor()
	if cursor < 0 || cursor >= len(s.target) {
		return nil
	}
	ref := s.target[cursor]
	if ref.Kind != config.ScopeKindRegion {
		return nil
	}
	return []config.RegionScopeID{config.RegionScopeID(ref.ID)}
}

func (s *contextTableScreen) submitGroup(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.group.Value(contextGroupAliasField))
	if alias == "" {
		m.status = "⚠ group alias is required"
		return nil
	}
	if _, exists := m.contextIndex.ScopeByAlias(alias); exists {
		m.status = "⚠ scope alias already exists: " + alias
		return nil
	}
	id := newGroupScopeID(alias, m.cfg)
	group := config.GroupScope{
		ID:             id,
		Alias:          alias,
		RegionScopeIDs: append([]config.RegionScopeID(nil), s.groupIDs...),
	}
	m.cfg.GroupScopes = append(m.cfg.GroupScopes, group)
	m.cfg.ScopeAliasReservations = append(m.cfg.ScopeAliasReservations, config.ScopeAliasReservation{
		Alias:     alias,
		OwnerKind: config.AliasOwnerGroupScope,
		OwnerID:   string(id),
	})
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.GroupScopes = m.cfg.GroupScopes[:len(m.cfg.GroupScopes)-1]
		m.cfg.ScopeAliasReservations = m.cfg.ScopeAliasReservations[:len(m.cfg.ScopeAliasReservations)-1]
		m.status = "⚠ could not create group: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	s.groupIDs = nil
	s.forms.group.Blur()
	_ = s.open(m, contextTableResources)
	m.status = fmt.Sprintf("created group scope %s from %d region scope(s)", alias, len(group.RegionScopeIDs))
	return nil
}
