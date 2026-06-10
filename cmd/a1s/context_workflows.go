package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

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

func (m *model) refreshContextRuntimeFromConfig() []string {
	idx, issues := m.cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) > 0 {
		return issues
	}
	m.contextIndex = idx
	m.contextIssues = nil
	if m.contextRuntime != nil {
		m.contextRuntime.index = idx
		m.contextRuntime.resolved = map[config.RegionScopeID]*resourceContextRuntime{}
		if resolver, ok := m.contextRuntime.resolver.(*contextCredentialResolver); ok {
			resolver.index = idx
			resolver.syncCreds(m.creds)
		}
	} else {
		m.contextRuntime = newContextRuntime(idx, newContextCredentialResolver(idx, m.creds))
	}
	return nil
}
