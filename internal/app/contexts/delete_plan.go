package contexts

import (
	"fmt"
	"sort"

	"github.com/chucklehead-dev/a1s/internal/config"
)

type DeletePlan struct {
	Kind           TableKind
	CredentialIDs  map[config.CredentialID]struct{}
	ResourceIDs    map[config.RegionScopeID]struct{}
	GroupIDs       map[config.GroupScopeID]struct{}
	ModifiedGroups map[config.GroupScopeID][]config.RegionScopeID
	// TagScopeIDs are dependent tag scopes deleted by the cascade: a tag
	// scope cannot outlive its base region scope or base group scope. A
	// group that is merely pruned (ModifiedGroups) keeps its tag scopes.
	TagScopeIDs map[config.TagScopeID]struct{}
	Lines       []string
}

func (c *Component) buildDeletePlan(h Host) DeletePlan {
	s := &c.Table
	_ = s
	plan := newDeletePlan(s.Kind)
	switch s.Kind {
	case TableCredentials:
		cursor := s.Tbl.Cursor()
		if cursor >= 0 && cursor < len(h.Config().Credentials) {
			plan.addCredential((*h.Config()), h.Config().Credentials[cursor].ID)
		}
	case TableResources:
		if s.Marks.Count() > 0 {
			for _, ref := range s.Target {
				if s.Marks.Marked(ref) {
					plan.addTarget((*h.Config()), ref)
				}
			}
		} else {
			cursor := s.Tbl.Cursor()
			if cursor >= 0 && cursor < len(s.Target) {
				plan.addTarget((*h.Config()), s.Target[cursor])
			}
		}
	}
	plan.computeGroupMutations((*h.Config()))
	plan.computeTagScopeCascade((*h.Config()))
	return plan
}

func newDeletePlan(kind TableKind) DeletePlan {
	return DeletePlan{
		Kind:           kind,
		CredentialIDs:  map[config.CredentialID]struct{}{},
		ResourceIDs:    map[config.RegionScopeID]struct{}{},
		GroupIDs:       map[config.GroupScopeID]struct{}{},
		ModifiedGroups: map[config.GroupScopeID][]config.RegionScopeID{},
		TagScopeIDs:    map[config.TagScopeID]struct{}{},
	}
}

func (p *DeletePlan) empty() bool {
	return len(p.CredentialIDs) == 0 && len(p.ResourceIDs) == 0 && len(p.GroupIDs) == 0
}

func (p *DeletePlan) addTarget(cfg config.Config, ref config.ScopeRef) {
	switch ref.Kind {
	case config.ScopeKindRegion:
		p.addResource(cfg, config.RegionScopeID(ref.ID))
	case config.ScopeKindGroup:
		p.addGroup(config.GroupScopeID(ref.ID))
	}
}

func (p *DeletePlan) addCredential(cfg config.Config, id config.CredentialID) {
	if _, ok := p.CredentialIDs[id]; ok || id == "" {
		return
	}
	p.CredentialIDs[id] = struct{}{}
	if credential, ok := CredentialContextByID(cfg, id); ok && credential.Provider == config.CredentialProviderSSORegistration {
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

// CredentialContextByID looks a credential up by ID in raw config order.
func CredentialContextByID(cfg config.Config, id config.CredentialID) (config.Credential, bool) {
	for _, credential := range cfg.Credentials {
		if credential.ID == id {
			return credential, true
		}
	}
	return config.Credential{}, false
}

func (p *DeletePlan) addResource(cfg config.Config, id config.RegionScopeID) {
	if _, ok := p.ResourceIDs[id]; ok || id == "" {
		return
	}
	p.ResourceIDs[id] = struct{}{}
	for {
		addedGroup := false
		for _, group := range cfg.GroupScopes {
			if _, deleted := p.GroupIDs[group.ID]; deleted {
				continue
			}
			remaining := 0
			for _, member := range group.RegionScopeIDs {
				if _, deleted := p.ResourceIDs[member]; !deleted {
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

func (p *DeletePlan) addGroup(id config.GroupScopeID) {
	if id == "" {
		return
	}
	p.GroupIDs[id] = struct{}{}
	delete(p.ModifiedGroups, id)
}

func (p *DeletePlan) computeGroupMutations(cfg config.Config) {
	for _, group := range cfg.GroupScopes {
		if _, deleted := p.GroupIDs[group.ID]; deleted {
			continue
		}
		changed := false
		members := make([]config.RegionScopeID, 0, len(group.RegionScopeIDs))
		for _, member := range group.RegionScopeIDs {
			if _, deleted := p.ResourceIDs[member]; deleted {
				changed = true
				continue
			}
			members = append(members, member)
		}
		if changed {
			if len(members) == 0 {
				p.addGroup(group.ID)
			} else {
				p.ModifiedGroups[group.ID] = members
			}
		}
	}
}

// computeTagScopeCascade marks every tag scope whose base is deleted by the
// plan. Derived purely from the final ResourceIDs/GroupIDs sets, so it runs
// after the group mutations are computed; a pruned group keeps its tag
// scopes (their queries fan out over the remaining members).
func (p *DeletePlan) computeTagScopeCascade(cfg config.Config) {
	for _, ts := range cfg.TagScopes {
		if _, ok := p.ResourceIDs[ts.BaseRegionScopeID]; ok && ts.BaseRegionScopeID != "" {
			p.TagScopeIDs[ts.ID] = struct{}{}
			continue
		}
		if _, ok := p.GroupIDs[ts.BaseGroupScopeID]; ok && ts.BaseGroupScopeID != "" {
			p.TagScopeIDs[ts.ID] = struct{}{}
		}
	}
}

func (p *DeletePlan) finish(c *Component, h Host) {
	p.Lines = p.previewLines(c, h)
}

func (p *DeletePlan) previewLines(c *Component, h Host) []string {
	lines := []string{}
	for _, id := range sortedCredentialIDs(p.CredentialIDs) {
		lines = append(lines, "Credential: "+credentialAlias(c, h, id))
	}
	for _, id := range sortedResourceIDs(p.ResourceIDs) {
		lines = append(lines, "Region scope: "+resourceContextAlias(c, h, id))
	}
	for _, id := range sortedGroupIDs(p.GroupIDs) {
		lines = append(lines, "Group scope: "+groupContextAlias(c, h, id))
	}
	for _, id := range sortedTagScopeIDs(p.TagScopeIDs) {
		lines = append(lines, "Tag scope: "+tagScopeAlias(c, id))
	}
	for _, id := range sortedModifiedGroupIDs(p.ModifiedGroups) {
		lines = append(lines, fmt.Sprintf("Update group: %s (%d member(s) remain)", groupContextAlias(c, h, id), len(p.ModifiedGroups[id])))
	}
	if len(lines) == 0 {
		return []string{"No credential or scope records selected."}
	}
	return lines
}

func applyContextDeletePlan(cfg *config.Config, creds *config.Creds, plan DeletePlan) (bool, bool) {
	removedActive := activeTargetDeleted(cfg.ActiveScope, plan)
	modifiedActiveGroup := cfg.ActiveScope.Kind == config.ScopeKindGroup && plan.groupModified(config.GroupScopeID(cfg.ActiveScope.ID))
	if removedActive {
		cfg.ActiveScope = config.ActiveScope{}
	}
	cfg.Credentials = filterCredentials(cfg.Credentials, plan.CredentialIDs)
	cfg.RegionScopes = filterRegionScopes(cfg.RegionScopes, plan.ResourceIDs)
	cfg.GroupScopes = rewriteGroupScopes(cfg.GroupScopes, plan)
	cfg.TagScopes = filterTagScopes(cfg.TagScopes, plan.TagScopeIDs)
	cfg.ScopeAliasReservations = filterScopeAliasReservations(cfg.ScopeAliasReservations, plan)
	if creds.SSORegistrations != nil {
		for id := range plan.CredentialIDs {
			delete(creds.SSORegistrations, id)
		}
	}
	return removedActive, modifiedActiveGroup
}

func activeTargetDeleted(active config.ActiveScope, plan DeletePlan) bool {
	switch active.Kind {
	case config.ScopeKindRegion:
		_, ok := plan.ResourceIDs[config.RegionScopeID(active.ID)]
		return ok
	case config.ScopeKindGroup:
		_, ok := plan.GroupIDs[config.GroupScopeID(active.ID)]
		return ok
	default:
		return false
	}
}

func (p DeletePlan) groupModified(id config.GroupScopeID) bool {
	_, ok := p.ModifiedGroups[id]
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

func rewriteGroupScopes(values []config.GroupScope, plan DeletePlan) []config.GroupScope {
	out := values[:0]
	for _, value := range values {
		if _, ok := plan.GroupIDs[value.ID]; ok {
			continue
		}
		if members, ok := plan.ModifiedGroups[value.ID]; ok {
			value.RegionScopeIDs = append([]config.RegionScopeID(nil), members...)
		}
		out = append(out, value)
	}
	return out
}

func filterTagScopes(values []config.TagScope, deleted map[config.TagScopeID]struct{}) []config.TagScope {
	out := values[:0]
	for _, value := range values {
		if _, ok := deleted[value.ID]; !ok {
			out = append(out, value)
		}
	}
	return out
}

func filterScopeAliasReservations(values []config.ScopeAliasReservation, plan DeletePlan) []config.ScopeAliasReservation {
	out := values[:0]
	for _, value := range values {
		switch value.OwnerKind {
		case config.AliasOwnerRegionScope:
			if _, ok := plan.ResourceIDs[config.RegionScopeID(value.OwnerID)]; ok {
				continue
			}
		case config.AliasOwnerGroupScope:
			if _, ok := plan.GroupIDs[config.GroupScopeID(value.OwnerID)]; ok {
				continue
			}
		case config.AliasOwnerTagScope:
			if _, ok := plan.TagScopeIDs[config.TagScopeID(value.OwnerID)]; ok {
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

func sortedTagScopeIDs(values map[config.TagScopeID]struct{}) []config.TagScopeID {
	out := make([]config.TagScopeID, 0, len(values))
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
