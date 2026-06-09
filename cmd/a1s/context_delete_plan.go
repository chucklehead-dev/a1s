package main

import (
	"fmt"
	"sort"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type contextDeletePlan struct {
	kind           contextTableKind
	credentialIDs  map[config.CredentialID]struct{}
	resourceIDs    map[config.RegionScopeID]struct{}
	groupIDs       map[config.GroupScopeID]struct{}
	modifiedGroups map[config.GroupScopeID][]config.RegionScopeID
	lines          []string
}

func (s *contextTableScreen) buildDeletePlan(m *model) contextDeletePlan {
	plan := newContextDeletePlan(s.kind)
	switch s.kind {
	case contextTableCredentials:
		cursor := s.tbl.Cursor()
		if cursor >= 0 && cursor < len(m.cfg.Credentials) {
			plan.addCredential(m.cfg, m.cfg.Credentials[cursor].ID)
		}
	case contextTableResources:
		if s.marks.Count() > 0 {
			for _, ref := range s.target {
				if s.marks.Marked(ref) {
					plan.addTarget(m.cfg, ref)
				}
			}
		} else {
			cursor := s.tbl.Cursor()
			if cursor >= 0 && cursor < len(s.target) {
				plan.addTarget(m.cfg, s.target[cursor])
			}
		}
	}
	plan.computeGroupMutations(m.cfg)
	return plan
}

func newContextDeletePlan(kind contextTableKind) contextDeletePlan {
	return contextDeletePlan{
		kind:           kind,
		credentialIDs:  map[config.CredentialID]struct{}{},
		resourceIDs:    map[config.RegionScopeID]struct{}{},
		groupIDs:       map[config.GroupScopeID]struct{}{},
		modifiedGroups: map[config.GroupScopeID][]config.RegionScopeID{},
	}
}

func (p *contextDeletePlan) empty() bool {
	return len(p.credentialIDs) == 0 && len(p.resourceIDs) == 0 && len(p.groupIDs) == 0
}

func (p *contextDeletePlan) addTarget(cfg config.Config, ref config.ScopeRef) {
	switch ref.Kind {
	case config.ScopeKindRegion:
		p.addResource(cfg, config.RegionScopeID(ref.ID))
	case config.ScopeKindGroup:
		p.addGroup(config.GroupScopeID(ref.ID))
	}
}

func (p *contextDeletePlan) addCredential(cfg config.Config, id config.CredentialID) {
	if _, ok := p.credentialIDs[id]; ok || id == "" {
		return
	}
	p.credentialIDs[id] = struct{}{}
	if credential, ok := credentialContextByID(cfg, id); ok && credential.Provider == config.CredentialProviderSSORegistration {
		for _, child := range cfg.Credentials {
			if child.Provider == config.CredentialProviderSSORole && child.SSORole != nil && child.SSORole.RegistrationCredentialID == id {
				p.addCredential(cfg, child.ID)
			}
		}
	}
	for _, credential := range cfg.Credentials {
		if credential.Provider == config.CredentialProviderAssumeRole && credential.AssumeRole != nil && credential.AssumeRole.SourceCredentialID == id {
			p.addCredential(cfg, credential.ID)
		}
	}
	for _, resource := range cfg.RegionScopes {
		if resource.CredentialID == id {
			p.addResource(cfg, resource.ID)
		}
	}
}

func credentialContextByID(cfg config.Config, id config.CredentialID) (config.Credential, bool) {
	for _, credential := range cfg.Credentials {
		if credential.ID == id {
			return credential, true
		}
	}
	return config.Credential{}, false
}

func (p *contextDeletePlan) addResource(cfg config.Config, id config.RegionScopeID) {
	if _, ok := p.resourceIDs[id]; ok || id == "" {
		return
	}
	p.resourceIDs[id] = struct{}{}
	for {
		addedGroup := false
		for _, group := range cfg.GroupScopes {
			if _, deleted := p.groupIDs[group.ID]; deleted {
				continue
			}
			remaining := 0
			for _, member := range group.RegionScopeIDs {
				if _, deleted := p.resourceIDs[member]; !deleted {
					remaining++
				}
			}
			if remaining == 0 {
				p.addGroup(group.ID)
				addedGroup = true
			}
		}
		if !addedGroup {
			break
		}
	}
}

func (p *contextDeletePlan) addGroup(id config.GroupScopeID) {
	if id == "" {
		return
	}
	p.groupIDs[id] = struct{}{}
	delete(p.modifiedGroups, id)
}

func (p *contextDeletePlan) computeGroupMutations(cfg config.Config) {
	for _, group := range cfg.GroupScopes {
		if _, deleted := p.groupIDs[group.ID]; deleted {
			continue
		}
		changed := false
		members := make([]config.RegionScopeID, 0, len(group.RegionScopeIDs))
		for _, member := range group.RegionScopeIDs {
			if _, deleted := p.resourceIDs[member]; deleted {
				changed = true
				continue
			}
			members = append(members, member)
		}
		if changed {
			if len(members) == 0 {
				p.addGroup(group.ID)
			} else {
				p.modifiedGroups[group.ID] = members
			}
		}
	}
}

func (p *contextDeletePlan) finish(m *model) {
	p.lines = p.previewLines(m)
}

func (p contextDeletePlan) previewLines(m *model) []string {
	lines := []string{}
	for _, id := range sortedCredentialIDs(p.credentialIDs) {
		lines = append(lines, "Credential: "+credentialAlias(m, id))
	}
	for _, id := range sortedResourceIDs(p.resourceIDs) {
		lines = append(lines, "Region scope: "+resourceContextAlias(m, id))
	}
	for _, id := range sortedGroupIDs(p.groupIDs) {
		lines = append(lines, "Group scope: "+groupContextAlias(m, id))
	}
	for _, id := range sortedModifiedGroupIDs(p.modifiedGroups) {
		lines = append(lines, fmt.Sprintf("Update group: %s (%d member(s) remain)", groupContextAlias(m, id), len(p.modifiedGroups[id])))
	}
	if len(lines) == 0 {
		return []string{"No credential or scope records selected."}
	}
	return lines
}

func applyContextDeletePlan(cfg *config.Config, creds *config.Creds, plan contextDeletePlan) (bool, bool) {
	removedActive := activeTargetDeleted(cfg.ActiveScope, plan)
	modifiedActiveGroup := cfg.ActiveScope.Kind == config.ScopeKindGroup && plan.groupModified(config.GroupScopeID(cfg.ActiveScope.ID))
	if removedActive {
		cfg.ActiveScope = config.ActiveScope{}
	}
	cfg.Credentials = filterCredentials(cfg.Credentials, plan.credentialIDs)
	cfg.RegionScopes = filterRegionScopes(cfg.RegionScopes, plan.resourceIDs)
	cfg.GroupScopes = rewriteGroupScopes(cfg.GroupScopes, plan)
	cfg.ScopeAliasReservations = filterScopeAliasReservations(cfg.ScopeAliasReservations, plan)
	if creds.SSORegistrations != nil {
		for id := range plan.credentialIDs {
			delete(creds.SSORegistrations, id)
		}
	}
	return removedActive, modifiedActiveGroup
}

func activeTargetDeleted(active config.ActiveScope, plan contextDeletePlan) bool {
	switch active.Kind {
	case config.ScopeKindRegion:
		_, ok := plan.resourceIDs[config.RegionScopeID(active.ID)]
		return ok
	case config.ScopeKindGroup:
		_, ok := plan.groupIDs[config.GroupScopeID(active.ID)]
		return ok
	default:
		return false
	}
}

func (p contextDeletePlan) groupModified(id config.GroupScopeID) bool {
	_, ok := p.modifiedGroups[id]
	return ok
}

func filterCredentials(values []config.Credential, deleted map[config.CredentialID]struct{}) []config.Credential {
	out := values[:0]
	for _, value := range values {
		if _, ok := deleted[value.ID]; !ok {
			out = append(out, value)
		}
	}
	return out
}

func filterRegionScopes(values []config.RegionScope, deleted map[config.RegionScopeID]struct{}) []config.RegionScope {
	out := values[:0]
	for _, value := range values {
		if _, ok := deleted[value.ID]; !ok {
			out = append(out, value)
		}
	}
	return out
}

func rewriteGroupScopes(values []config.GroupScope, plan contextDeletePlan) []config.GroupScope {
	out := values[:0]
	for _, value := range values {
		if _, ok := plan.groupIDs[value.ID]; ok {
			continue
		}
		if members, ok := plan.modifiedGroups[value.ID]; ok {
			value.RegionScopeIDs = append([]config.RegionScopeID(nil), members...)
		}
		out = append(out, value)
	}
	return out
}

func filterScopeAliasReservations(values []config.ScopeAliasReservation, plan contextDeletePlan) []config.ScopeAliasReservation {
	out := values[:0]
	for _, value := range values {
		switch value.OwnerKind {
		case config.AliasOwnerRegionScope:
			if _, ok := plan.resourceIDs[config.RegionScopeID(value.OwnerID)]; ok {
				continue
			}
		case config.AliasOwnerGroupScope:
			if _, ok := plan.groupIDs[config.GroupScopeID(value.OwnerID)]; ok {
				continue
			}
		}
		out = append(out, value)
	}
	return out
}

func sortedCredentialIDs(values map[config.CredentialID]struct{}) []config.CredentialID {
	out := make([]config.CredentialID, 0, len(values))
	for id := range values {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedResourceIDs(values map[config.RegionScopeID]struct{}) []config.RegionScopeID {
	out := make([]config.RegionScopeID, 0, len(values))
	for id := range values {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedGroupIDs(values map[config.GroupScopeID]struct{}) []config.GroupScopeID {
	out := make([]config.GroupScopeID, 0, len(values))
	for id := range values {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedModifiedGroupIDs(values map[config.GroupScopeID][]config.RegionScopeID) []config.GroupScopeID {
	out := make([]config.GroupScopeID, 0, len(values))
	for id := range values {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
