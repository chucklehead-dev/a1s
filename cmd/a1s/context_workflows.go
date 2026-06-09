package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func (s *contextTableScreen) submitAssumeRoleCredential(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleAliasField))
	if alias == "" {
		m.status = "⚠ credential alias is required"
		return nil
	}
	if credentialAliasExists(m.cfg, alias) {
		m.status = "⚠ credential alias already exists: " + alias
		return nil
	}
	sourceValue := s.forms.assumeRole.Value(contextAssumeRoleSourceField)
	sourceID, _, ok := resolveCredential(m.cfg, sourceValue)
	if !ok {
		m.status = "⚠ unknown source credential: " + strings.TrimSpace(sourceValue)
		return nil
	}
	if source, ok := m.contextIndex.Credentials[sourceID]; ok && source.Provider == config.CredentialProviderSSORegistration {
		m.status = "⚠ SSO registration credentials cannot be assume-role sources"
		return nil
	}
	roleARN := strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleRoleARNField))
	if roleARN == "" {
		m.status = "⚠ role ARN is required"
		return nil
	}
	durationSeconds, ok := parseOptionalInt32(s.forms.assumeRole.Value(contextAssumeRoleDurationSecondsField))
	if !ok {
		m.status = "⚠ duration seconds must be a positive integer"
		return nil
	}
	tags, ok := parseCredentialTags(s.forms.assumeRole.Value(contextAssumeRoleTagsField))
	if !ok {
		m.status = "⚠ tags must be comma-separated key=value pairs"
		return nil
	}
	credential := config.Credential{
		ID:       newCredentialID(alias, m.cfg),
		Alias:    alias,
		Provider: config.CredentialProviderAssumeRole,
		AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: sourceID,
			RoleARN:            roleARN,
			SessionName:        strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleSessionNameField)),
			ExternalID:         strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleExternalIDField)),
			Policy:             strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRolePolicyField)),
			SourceIdentity:     strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleSourceIdentityField)),
			SerialNumber:       strings.TrimSpace(s.forms.assumeRole.Value(contextAssumeRoleMFASerialField)),
			Tags:               tags,
			TransitiveTagKeys:  splitCSV(s.forms.assumeRole.Value(contextAssumeRoleTransitiveTagKeysField)),
			DurationSeconds:    durationSeconds,
		},
	}
	m.cfg.Credentials = append(m.cfg.Credentials, credential)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:len(m.cfg.Credentials)-1]
		m.status = "⚠ could not create credential: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	s.forms.assumeRole.Blur()
	_ = s.open(m, contextTableCredentials)
	m.status = "created assume-role credential " + alias
	return nil
}

func (s *contextTableScreen) submitSDKCredential(m *model) tea.Cmd {
	alias := strings.TrimSpace(s.forms.sdk.Value(contextSDKAliasField))
	if alias == "" {
		m.status = "⚠ credential alias is required"
		return nil
	}
	if credentialAliasExists(m.cfg, alias) {
		m.status = "⚠ credential alias already exists: " + alias
		return nil
	}
	id := newCredentialID(alias, m.cfg)
	credential := config.Credential{
		ID:       id,
		Alias:    alias,
		Provider: config.CredentialProviderSDKProfile,
	}
	if profile := strings.TrimSpace(s.forms.sdk.Value(contextSDKProfileField)); profile != "" {
		credential.SDKProfile = &config.SDKProfileCredentialProvider{Profile: profile}
	}
	m.cfg.Credentials = append(m.cfg.Credentials, credential)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		m.cfg.Credentials = m.cfg.Credentials[:len(m.cfg.Credentials)-1]
		m.status = "⚠ could not create credential: " + strings.Join(issues, "; ")
		return nil
	}
	m.persistConfig()
	s.mode = contextTableModeTable
	s.forms.sdk.Blur()
	_ = s.open(m, contextTableCredentials)
	m.status = "created SDK credential " + alias
	return nil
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
