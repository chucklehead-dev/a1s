package config

import (
	"fmt"
	"sort"
	"strings"
)

type ScopeRef struct {
	Kind ScopeKind
	ID   string
}

func (r ScopeRef) Complete() bool {
	return (r.Kind == ScopeKindRegion || r.Kind == ScopeKindGroup) && r.ID != ""
}

func (r ScopeRef) RegionScopeID() (RegionScopeID, bool) {
	if r.Kind != ScopeKindRegion || r.ID == "" {
		return "", false
	}
	return RegionScopeID(r.ID), true
}

func (r ScopeRef) GroupScopeID() (GroupScopeID, bool) {
	if r.Kind != ScopeKindGroup || r.ID == "" {
		return "", false
	}
	return GroupScopeID(r.ID), true
}

func (r ScopeRef) TagScopeID() (TagScopeID, bool) {
	if r.Kind != ScopeKindTag || r.ID == "" {
		return "", false
	}
	return TagScopeID(r.ID), true
}

type ScopeIndex struct {
	Credentials         map[CredentialID]Credential
	RegionScopes        map[RegionScopeID]RegionScope
	GroupScopes         map[GroupScopeID]GroupScope
	TagScopes           map[TagScopeID]TagScope
	ScopeAliases        map[string]ScopeRef
	ResourceTypeAliases map[string]string
}

func (c Config) ScopeIndex(builtinCommandAliases []string) (ScopeIndex, []string) {
	idx := ScopeIndex{
		Credentials:         map[CredentialID]Credential{},
		RegionScopes:        map[RegionScopeID]RegionScope{},
		GroupScopes:         map[GroupScopeID]GroupScope{},
		TagScopes:           map[TagScopeID]TagScope{},
		ScopeAliases:        map[string]ScopeRef{},
		ResourceTypeAliases: map[string]string{},
	}
	var issues []string

	credentialFirstUse := c.indexCredentials(&issues, &idx)
	for i, cc := range c.Credentials {
		c.validateCredential(&issues, idx, i, cc)
	}
	c.validateCredentialSourceChains(&issues, idx, credentialFirstUse)
	c.indexRegionScopes(&issues, &idx)
	c.indexGroupScopes(&issues, &idx)
	c.indexTagScopes(&issues, &idx)
	c.indexScopeAliases(&issues, &idx)
	c.indexResourceTypeAliases(&issues, &idx, builtinCommandAliases)
	c.validateActiveScope(&issues, idx)
	return idx, issues
}

// indexCredentials registers credentials by ID, reporting missing and
// duplicate IDs, and returns each ID's first-use position for the
// source-chain validation's stable error attribution.
func (c Config) indexCredentials(issues *[]string, idx *ScopeIndex) map[CredentialID]int {
	credentialFirstUse := map[CredentialID]int{}
	for i, cc := range c.Credentials {
		where := fmt.Sprintf("credentials[%d]", i)
		if cc.ID == "" {
			*issues = append(*issues, where+": id is required")
		} else if prev, ok := credentialFirstUse[cc.ID]; ok {
			*issues = append(*issues, fmt.Sprintf("%s: duplicate id %q first used by credentials[%d]", where, cc.ID, prev))
		} else {
			credentialFirstUse[cc.ID] = i
			idx.Credentials[cc.ID] = cc
		}
	}
	return credentialFirstUse
}

// indexRegionScopes registers region scopes by ID and validates each scope's
// credential reference and region field. Credentials must already be indexed.
func (c Config) indexRegionScopes(issues *[]string, idx *ScopeIndex) {
	regionFirstUse := map[RegionScopeID]int{}
	for i, rc := range c.RegionScopes {
		where := fmt.Sprintf("regionScopes[%d]", i)
		if rc.ID == "" {
			*issues = append(*issues, where+": id is required")
		} else if prev, ok := regionFirstUse[rc.ID]; ok {
			*issues = append(*issues, fmt.Sprintf("%s: duplicate id %q first used by regionScopes[%d]", where, rc.ID, prev))
		} else {
			regionFirstUse[rc.ID] = i
			idx.RegionScopes[rc.ID] = rc
		}
		if rc.CredentialID == "" {
			*issues = append(*issues, where+": credentialId is required")
		} else if credential, ok := idx.Credentials[rc.CredentialID]; !ok {
			*issues = append(*issues, fmt.Sprintf("%s: credentialId %q does not exist", where, rc.CredentialID))
		} else if !credentialProviderResolvesAWS(credential.Provider) {
			*issues = append(*issues, fmt.Sprintf("%s: credentialId %q uses provider %q, which cannot resolve AWS credentials", where, rc.CredentialID, credential.Provider))
		}
		if strings.TrimSpace(rc.Region) == "" {
			*issues = append(*issues, where+": region is required")
		}
	}
}

// indexGroupScopes registers group scopes by ID and validates each group's
// member list. Region scopes must already be indexed.
func (c Config) indexGroupScopes(issues *[]string, idx *ScopeIndex) {
	groupFirstUse := map[GroupScopeID]int{}
	for i, gc := range c.GroupScopes {
		where := fmt.Sprintf("groupScopes[%d]", i)
		if gc.ID == "" {
			*issues = append(*issues, where+": id is required")
		} else if prev, ok := groupFirstUse[gc.ID]; ok {
			*issues = append(*issues, fmt.Sprintf("%s: duplicate id %q first used by groupScopes[%d]", where, gc.ID, prev))
		} else {
			groupFirstUse[gc.ID] = i
			idx.GroupScopes[gc.ID] = gc
		}
		if len(gc.RegionScopeIDs) == 0 {
			*issues = append(*issues, where+": regionScopeIds must not be empty")
		}
		validateGroupMembers(issues, idx, where, gc.RegionScopeIDs)
	}
}

// indexTagScopes registers tag scopes by ID and validates each scope's base
// reference and filter entries. Region and group scopes must already be
// indexed. The base is exactly one RegionScope or one GroupScope; a tag
// scope cannot outlive its base (scope deletion cascades to dependents).
func (c Config) indexTagScopes(issues *[]string, idx *ScopeIndex) {
	tagFirstUse := map[TagScopeID]int{}
	for i, ts := range c.TagScopes {
		where := fmt.Sprintf("tagScopes[%d]", i)
		if ts.ID == "" {
			*issues = append(*issues, where+": id is required")
		} else if prev, ok := tagFirstUse[ts.ID]; ok {
			*issues = append(*issues, fmt.Sprintf("%s: duplicate id %q first used by tagScopes[%d]", where, ts.ID, prev))
		} else {
			tagFirstUse[ts.ID] = i
			idx.TagScopes[ts.ID] = ts
		}
		hasRegionBase := ts.BaseRegionScopeID != ""
		hasGroupBase := ts.BaseGroupScopeID != ""
		switch {
		case !hasRegionBase && !hasGroupBase:
			*issues = append(*issues, where+": exactly one of baseRegionScopeId or baseGroupScopeId is required")
		case hasRegionBase && hasGroupBase:
			*issues = append(*issues, where+": baseRegionScopeId and baseGroupScopeId are mutually exclusive")
		case hasRegionBase:
			if _, ok := idx.RegionScopes[ts.BaseRegionScopeID]; !ok {
				*issues = append(*issues, fmt.Sprintf("%s: baseRegionScopeId %q does not exist", where, ts.BaseRegionScopeID))
			}
		default:
			if _, ok := idx.GroupScopes[ts.BaseGroupScopeID]; !ok {
				*issues = append(*issues, fmt.Sprintf("%s: baseGroupScopeId %q does not exist", where, ts.BaseGroupScopeID))
			}
		}
		if len(ts.Filters) == 0 {
			*issues = append(*issues, where+": filters must not be empty")
		}
		for j, entry := range ts.Filters {
			if strings.TrimSpace(entry.Key) == "" {
				*issues = append(*issues, fmt.Sprintf("%s.filters[%d]: key is required", where, j))
			}
		}
	}
}

// validateGroupMembers checks one group's member list for empty, duplicate,
// and dangling region-scope references.
func validateGroupMembers(issues *[]string, idx *ScopeIndex, where string, memberIDs []RegionScopeID) {
	seenMembers := map[RegionScopeID]int{}
	for j, memberID := range memberIDs {
		if memberID == "" {
			*issues = append(*issues, fmt.Sprintf("%s.regionScopeIds[%d]: regionScope id is required", where, j))
			continue
		}
		if prev, ok := seenMembers[memberID]; ok {
			*issues = append(*issues, fmt.Sprintf("%s.regionScopeIds[%d]: duplicate member %q first used at regionScopeIds[%d]", where, j, memberID, prev))
		} else {
			seenMembers[memberID] = j
		}
		if _, ok := idx.RegionScopes[memberID]; !ok {
			*issues = append(*issues, fmt.Sprintf("%s.regionScopeIds[%d]: regionScope %q does not exist", where, j, memberID))
		}
	}
}

func (c Config) validateCredential(issues *[]string, idx ScopeIndex, i int, cc Credential) {
	where := fmt.Sprintf("credentials[%d]", i)
	switch cc.Provider {
	case CredentialProviderSDKProfile:
		// SDK provider needs no payload; profile is optional.
	case CredentialProviderSSORegistration:
		validateSSORegistrationCredential(issues, where, cc.SSORegistration)
	case CredentialProviderSSORole:
		validateSSORoleCredential(issues, idx, where, cc.SSORole)
	case CredentialProviderAssumeRole:
		validateAssumeRoleCredential(issues, idx, where, cc.AssumeRole)
	default:
		*issues = append(*issues, fmt.Sprintf("%s: provider %q is not supported", where, cc.Provider))
	}
}

func validateSSORegistrationCredential(issues *[]string, where string, p *SSORegistrationCredentialProvider) {
	if p == nil {
		*issues = append(*issues, where+": ssoRegistration provider details are required")
		return
	}
	if strings.TrimSpace(p.StartURL) == "" {
		*issues = append(*issues, where+": ssoRegistration.startUrl is required")
	}
	if strings.TrimSpace(p.Region) == "" {
		*issues = append(*issues, where+": ssoRegistration.region is required")
	}
}

func validateSSORoleCredential(issues *[]string, idx ScopeIndex, where string, p *SSORoleCredentialProvider) {
	if p == nil {
		*issues = append(*issues, where+": ssoRole provider details are required")
		return
	}
	registrationID := p.RegistrationCredentialID
	if registrationID == "" {
		*issues = append(*issues, where+": ssoRole.registrationCredentialId is required")
	} else if registration, ok := idx.Credentials[registrationID]; !ok {
		*issues = append(*issues, fmt.Sprintf("%s: ssoRole.registrationCredentialId %q does not exist", where, registrationID))
	} else if registration.Provider != CredentialProviderSSORegistration {
		*issues = append(*issues, fmt.Sprintf("%s: ssoRole.registrationCredentialId %q uses provider %q, want %q", where, registrationID, registration.Provider, CredentialProviderSSORegistration))
	}
	if strings.TrimSpace(p.AccountID) == "" {
		*issues = append(*issues, where+": ssoRole.accountId is required")
	}
	if strings.TrimSpace(p.RoleName) == "" {
		*issues = append(*issues, where+": ssoRole.roleName is required")
	}
}

func validateAssumeRoleCredential(issues *[]string, idx ScopeIndex, where string, p *AssumeRoleCredentialProvider) {
	if p == nil {
		*issues = append(*issues, where+": assumeRole provider details are required")
		return
	}
	if p.SourceCredentialID == "" {
		*issues = append(*issues, where+": assumeRole.sourceCredentialId is required")
	} else if source, ok := idx.Credentials[p.SourceCredentialID]; !ok {
		*issues = append(*issues, fmt.Sprintf("%s: assumeRole.sourceCredentialId %q does not exist", where, p.SourceCredentialID))
	} else if !credentialProviderResolvesAWS(source.Provider) {
		*issues = append(*issues, fmt.Sprintf("%s: assumeRole.sourceCredentialId %q uses provider %q, which cannot resolve AWS credentials", where, p.SourceCredentialID, source.Provider))
	}
	if strings.TrimSpace(p.RoleARN) == "" {
		*issues = append(*issues, where+": assumeRole.roleArn is required")
	}
	if p.DurationSeconds < 0 {
		*issues = append(*issues, where+": assumeRole.durationSeconds cannot be negative")
	}
	for j, tag := range p.Tags {
		if strings.TrimSpace(tag.Key) == "" {
			*issues = append(*issues, fmt.Sprintf("%s: assumeRole.tags[%d].key is required", where, j))
		}
	}
	for j, key := range p.TransitiveTagKeys {
		if strings.TrimSpace(key) == "" {
			*issues = append(*issues, fmt.Sprintf("%s: assumeRole.transitiveTagKeys[%d] is required", where, j))
		}
	}
}

func (c Config) validateCredentialSourceChains(issues *[]string, idx ScopeIndex, firstUse map[CredentialID]int) {
	for _, cc := range c.Credentials {
		if cc.ID == "" || cc.Provider != CredentialProviderAssumeRole || cc.AssumeRole == nil {
			continue
		}
		where := fmt.Sprintf("credentials[%d]", firstUse[cc.ID])
		sourceID := cc.AssumeRole.SourceCredentialID
		source, ok := idx.Credentials[sourceID]
		if !ok {
			continue
		}
		if cc.AssumeRole.DurationSeconds > maxChainedAssumeRoleDurationSeconds && source.Provider == CredentialProviderAssumeRole {
			*issues = append(*issues, fmt.Sprintf("%s: assumeRole.durationSeconds cannot exceed %d when sourceCredentialId %q is also assumeRole", where, maxChainedAssumeRoleDurationSeconds, sourceID))
		}

		seen := map[CredentialID]bool{cc.ID: true}
		for source.Provider == CredentialProviderAssumeRole && source.AssumeRole != nil {
			if seen[source.ID] {
				*issues = append(*issues, fmt.Sprintf("%s: assumeRole source chain contains cycle at %q", where, source.ID))
				break
			}
			seen[source.ID] = true
			nextID := source.AssumeRole.SourceCredentialID
			next, ok := idx.Credentials[nextID]
			if !ok {
				break
			}
			source = next
		}
	}
}

func credentialProviderResolvesAWS(provider CredentialProviderKind) bool {
	switch provider {
	case CredentialProviderSDKProfile, CredentialProviderSSORole, CredentialProviderAssumeRole:
		return true
	default:
		return false
	}
}

func (c Config) indexScopeAliases(issues *[]string, idx *ScopeIndex) {
	reservedOwners := map[ScopeRef]string{}
	for i, reservation := range c.ScopeAliasReservations {
		where := fmt.Sprintf("scopeAliasReservations[%d]", i)
		alias := strings.TrimSpace(reservation.Alias)
		if alias == "" {
			*issues = append(*issues, where+": alias is required")
			continue
		}
		ref := ScopeRef{Kind: scopeKindForAliasOwner(reservation.OwnerKind), ID: reservation.OwnerID}
		if ref.Kind == "" || ref.ID == "" {
			*issues = append(*issues, where+": ownerKind and ownerId are required")
			continue
		}
		if !scopeExists(*idx, ref) {
			*issues = append(*issues, fmt.Sprintf("%s: owner %s %q does not exist", where, reservation.OwnerKind, reservation.OwnerID))
			continue
		}
		if ownerAlias, ok := persistedScopeAlias(*idx, ref); !ok || ownerAlias != alias {
			*issues = append(*issues, fmt.Sprintf("%s: alias %q does not match owner alias %q", where, alias, ownerAlias))
			continue
		}
		if prev, ok := idx.ScopeAliases[alias]; ok {
			*issues = append(*issues, fmt.Sprintf("%s: alias %q already belongs to %s", where, alias, describeScope(prev)))
			continue
		}
		idx.ScopeAliases[alias] = ref
		reservedOwners[ref] = alias
	}

	for i, rc := range c.RegionScopes {
		where := fmt.Sprintf("regionScopes[%d]", i)
		ref := ScopeRef{Kind: ScopeKindRegion, ID: string(rc.ID)}
		if _, ok := reservedOwners[ref]; ok {
			continue
		}
		recordScopeAlias(issues, idx.ScopeAliases, rc.Alias, where, ref)
	}
	for i, gc := range c.GroupScopes {
		where := fmt.Sprintf("groupScopes[%d]", i)
		ref := ScopeRef{Kind: ScopeKindGroup, ID: string(gc.ID)}
		if _, ok := reservedOwners[ref]; ok {
			continue
		}
		recordScopeAlias(issues, idx.ScopeAliases, gc.Alias, where, ref)
	}
	for i, ts := range c.TagScopes {
		where := fmt.Sprintf("tagScopes[%d]", i)
		ref := ScopeRef{Kind: ScopeKindTag, ID: string(ts.ID)}
		if _, ok := reservedOwners[ref]; ok {
			continue
		}
		recordScopeAlias(issues, idx.ScopeAliases, ts.Alias, where, ref)
	}
}

func (c Config) indexResourceTypeAliases(issues *[]string, idx *ScopeIndex, builtinCommandAliases []string) {
	builtins := map[string]bool{}
	for _, alias := range builtinCommandAliases {
		if alias = strings.TrimSpace(alias); alias != "" {
			builtins[alias] = true
		}
	}
	aliases := make([]string, 0, len(c.ResourceTypeAliases))
	for alias := range c.ResourceTypeAliases {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
		typeName := c.ResourceTypeAliases[alias]
		trimmedAlias := strings.TrimSpace(alias)
		if trimmedAlias == "" {
			*issues = append(*issues, "resourceTypeAliases: alias must not be empty")
			continue
		}
		if builtins[trimmedAlias] {
			*issues = append(*issues, fmt.Sprintf("resourceTypeAliases[%q]: conflicts with built-in command alias", alias))
		}
		if strings.TrimSpace(typeName) == "" {
			*issues = append(*issues, fmt.Sprintf("resourceTypeAliases[%q]: resource type is required", alias))
			continue
		}
		idx.ResourceTypeAliases[trimmedAlias] = typeName
	}
}

func (c Config) validateActiveScope(issues *[]string, idx ScopeIndex) {
	if c.ActiveScope.Kind == "" && c.ActiveScope.ID == "" && c.ActiveScope.ResourceType == "" {
		return
	}
	if !c.ActiveScope.Complete() {
		*issues = append(*issues, "activeScope: kind, id, and resourceType are required together")
		return
	}
	ref := ScopeRef{Kind: c.ActiveScope.Kind, ID: c.ActiveScope.ID}
	if !scopeExists(idx, ref) {
		switch ref.Kind {
		case ScopeKindRegion:
			*issues = append(*issues, fmt.Sprintf("activeScope: region scope %q does not exist", ref.ID))
		case ScopeKindGroup:
			*issues = append(*issues, fmt.Sprintf("activeScope: group scope %q does not exist", ref.ID))
		default:
			*issues = append(*issues, fmt.Sprintf("activeScope: kind %q is not supported", ref.Kind))
		}
	}
}

func scopeKindForAliasOwner(kind AliasOwnerKind) ScopeKind {
	switch kind {
	case AliasOwnerRegionScope:
		return ScopeKindRegion
	case AliasOwnerGroupScope:
		return ScopeKindGroup
	case AliasOwnerTagScope:
		return ScopeKindTag
	default:
		return ""
	}
}

func scopeExists(idx ScopeIndex, ref ScopeRef) bool {
	switch ref.Kind {
	case ScopeKindRegion:
		_, ok := idx.RegionScopes[RegionScopeID(ref.ID)]
		return ok
	case ScopeKindGroup:
		_, ok := idx.GroupScopes[GroupScopeID(ref.ID)]
		return ok
	case ScopeKindTag:
		_, ok := idx.TagScopes[TagScopeID(ref.ID)]
		return ok
	default:
		return false
	}
}

func persistedScopeAlias(idx ScopeIndex, ref ScopeRef) (string, bool) {
	switch ref.Kind {
	case ScopeKindRegion:
		rc, ok := idx.RegionScopes[RegionScopeID(ref.ID)]
		return strings.TrimSpace(rc.Alias), ok
	case ScopeKindGroup:
		gc, ok := idx.GroupScopes[GroupScopeID(ref.ID)]
		return strings.TrimSpace(gc.Alias), ok
	case ScopeKindTag:
		ts, ok := idx.TagScopes[TagScopeID(ref.ID)]
		return strings.TrimSpace(ts.Alias), ok
	default:
		return "", false
	}
}

func recordScopeAlias(issues *[]string, owners map[string]ScopeRef, alias, where string, ref ScopeRef) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return
	}
	if prev, ok := owners[alias]; ok {
		*issues = append(*issues, fmt.Sprintf("%s: alias %q already belongs to %s", where, alias, describeScope(prev)))
		return
	}
	owners[alias] = ref
}

func describeScope(ref ScopeRef) string {
	switch ref.Kind {
	case ScopeKindRegion:
		return fmt.Sprintf("regionScopes[%q]", ref.ID)
	case ScopeKindGroup:
		return fmt.Sprintf("groupScopes[%q]", ref.ID)
	case ScopeKindTag:
		return fmt.Sprintf("tagScopes[%q]", ref.ID)
	default:
		return fmt.Sprintf("%s[%q]", ref.Kind, ref.ID)
	}
}

func (idx ScopeIndex) ScopeByAlias(alias string) (ScopeRef, bool) {
	ref, ok := idx.ScopeAliases[strings.TrimSpace(alias)]
	return ref, ok
}

func (idx ScopeIndex) ResourceTypeByAlias(alias string) (string, bool) {
	typeName, ok := idx.ResourceTypeAliases[strings.TrimSpace(alias)]
	return typeName, ok
}

func (idx ScopeIndex) ResolveActiveScope(target ActiveScope) (ScopeRef, string, bool) {
	if !target.Complete() {
		return ScopeRef{}, "", false
	}
	ref := ScopeRef{Kind: target.Kind, ID: target.ID}
	if !scopeExists(idx, ref) {
		return ScopeRef{}, "", false
	}
	return ref, target.ResourceType, true
}

func (idx ScopeIndex) RegionScopesForScope(ref ScopeRef) ([]RegionScope, bool) {
	switch ref.Kind {
	case ScopeKindRegion:
		rc, ok := idx.RegionScopes[RegionScopeID(ref.ID)]
		if !ok {
			return nil, false
		}
		return []RegionScope{rc}, true
	case ScopeKindGroup:
		gc, ok := idx.GroupScopes[GroupScopeID(ref.ID)]
		if !ok {
			return nil, false
		}
		out := make([]RegionScope, 0, len(gc.RegionScopeIDs))
		for _, id := range gc.RegionScopeIDs {
			rc, ok := idx.RegionScopes[id]
			if !ok {
				return nil, false
			}
			out = append(out, rc)
		}
		return out, true
	default:
		return nil, false
	}
}
