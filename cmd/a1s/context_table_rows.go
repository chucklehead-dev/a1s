package main

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func contextTableRows(m *model, kind contextTableKind) ([]table.Row, []config.ScopeRef) {
	switch kind {
	case contextTableCredentials:
		return credentialContextRows(m), nil
	case contextTableResources:
		return resourceTargetRows(m)
	case contextTableAliases:
		return resourceTypeAliasRows(m), nil
	default:
		return nil, nil
	}
}

func resourceTypeAliasRows(m *model) []table.Row {
	byType := make(map[string][]string)
	for alias, typeName := range m.cfg.ResourceTypeAliases {
		if strings.TrimSpace(alias) == "" || strings.TrimSpace(typeName) == "" {
			continue
		}
		byType[typeName] = append(byType[typeName], alias)
	}
	typeNames := make([]string, 0, len(byType))
	for typeName := range byType {
		typeNames = append(typeNames, typeName)
		sort.Strings(byType[typeName])
	}
	sort.Strings(typeNames)
	rows := make([]table.Row, 0, len(typeNames))
	for _, typeName := range typeNames {
		rows = append(rows, table.Row{typeName, strings.Join(byType[typeName], ", ")})
	}
	return rows
}

func credentialContextRows(m *model) []table.Row {
	rows := make([]table.Row, 0, len(m.cfg.Credentials))
	for _, cc := range m.cfg.Credentials {
		rows = append(rows, table.Row{
			firstNonEmpty(cc.Alias, string(cc.ID)),
			string(cc.Provider),
			credentialContextParent(m, cc),
			credentialContextDetails(m, cc),
		})
	}
	return rows
}

func credentialContextParent(m *model, cc config.Credential) string {
	switch cc.Provider {
	case config.CredentialProviderSSORole:
		if cc.SSORole != nil {
			return credentialAlias(m, cc.SSORole.RegistrationCredentialID)
		}
	case config.CredentialProviderAssumeRole:
		if cc.AssumeRole != nil {
			return credentialAlias(m, cc.AssumeRole.SourceCredentialID)
		}
	}
	return ""
}

func credentialContextDetails(m *model, cc config.Credential) string {
	switch cc.Provider {
	case config.CredentialProviderSDKProfile:
		if cc.SDKProfile != nil && strings.TrimSpace(cc.SDKProfile.Profile) != "" {
			return "profile " + cc.SDKProfile.Profile
		}
		return "default SDK chain"
	case config.CredentialProviderSSORegistration:
		if cc.SSORegistration == nil {
			return ""
		}
		return strings.Join(nonEmpty([]string{
			"region " + cc.SSORegistration.Region,
			ssoCredentialStatus(m, cc.ID),
			cc.SSORegistration.StartURL,
		}), " | ")
	case config.CredentialProviderSSORole:
		if cc.SSORole == nil {
			return ""
		}
		parts := []string{
			firstNonEmpty(cc.SSORole.AccountName, cc.SSORole.AccountID),
			cc.SSORole.RoleName,
		}
		return strings.Join(nonEmpty(parts), " | ")
	case config.CredentialProviderAssumeRole:
		if cc.AssumeRole == nil {
			return ""
		}
		if strings.TrimSpace(cc.AssumeRole.RoleARN) == "" {
			return ""
		}
		return "role " + cc.AssumeRole.RoleARN
	default:
		return ""
	}
}

func resourceTargetRows(m *model) ([]table.Row, []config.ScopeRef) {
	rows := make([]table.Row, 0, len(m.cfg.RegionScopes)+len(m.cfg.GroupScopes))
	targets := make([]config.ScopeRef, 0, cap(rows))
	for _, rc := range m.cfg.RegionScopes {
		rows = append(rows, table.Row{
			firstNonEmpty(rc.Alias, string(rc.ID)),
			"region",
			regionScopeAccountID(m, rc),
			rc.Region,
			credentialAlias(m, rc.CredentialID),
		})
		targets = append(targets, config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(rc.ID)})
	}
	for _, group := range m.cfg.GroupScopes {
		rows = append(rows, table.Row{
			firstNonEmpty(group.Alias, string(group.ID)),
			"group",
			groupAccountIDSummary(m, group),
			groupRegionSummary(m, group),
			groupMemberSummary(m, group),
		})
		targets = append(targets, config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(group.ID)})
	}
	return rows, targets
}

func regionScopeAccountID(m *model, rc config.RegionScope) string {
	if rt := m.resourceRuntimeByID(rc.ID); rt != nil {
		if id := strings.TrimSpace(rt.credentialIdentity().AccountID); id != "" {
			return id
		}
	}
	return credentialAccountID(m, rc.CredentialID)
}

func credentialAccountID(m *model, id config.CredentialID) string {
	cc, ok := m.contextIndex.Credentials[id]
	if !ok {
		return ""
	}
	switch cc.Provider {
	case config.CredentialProviderSSORole:
		if cc.SSORole != nil {
			return cc.SSORole.AccountID
		}
	case config.CredentialProviderAssumeRole:
		if cc.AssumeRole != nil {
			return accountIDFromRoleARN(cc.AssumeRole.RoleARN)
		}
	}
	return ""
}

func accountIDFromRoleARN(arn string) string {
	parts := strings.Split(arn, ":")
	if len(parts) >= 5 && parts[0] == "arn" && parts[2] == "iam" {
		return parts[4]
	}
	return ""
}

func groupAccountIDSummary(m *model, group config.GroupScope) string {
	ids := make(map[string]struct{})
	for _, id := range group.RegionScopeIDs {
		if rc, ok := m.contextIndex.RegionScopes[id]; ok {
			if accountID := regionScopeAccountID(m, rc); accountID != "" {
				ids[accountID] = struct{}{}
			}
		}
	}
	return countOrOnlyValue(ids, "accounts")
}

func groupRegionSummary(m *model, group config.GroupScope) string {
	regions := make(map[string]struct{})
	for _, id := range group.RegionScopeIDs {
		if rc, ok := m.contextIndex.RegionScopes[id]; ok && strings.TrimSpace(rc.Region) != "" {
			regions[rc.Region] = struct{}{}
		}
	}
	return countOrOnlyValue(regions, "regions")
}

func countOrOnlyValue(values map[string]struct{}, label string) string {
	switch len(values) {
	case 0:
		return ""
	case 1:
		for value := range values {
			return value
		}
	}
	return fmt.Sprintf("%d %s", len(values), label)
}

func ssoCredentialStatus(m *model, id config.CredentialID) string {
	if m.creds.SSORegistrations == nil {
		return "none"
	}
	creds, ok := m.creds.SSORegistrations[id]
	if !ok || creds.IsZero() {
		return "none"
	}
	if creds.AccessToken != "" {
		return "token"
	}
	if creds.ClientID != "" {
		return "registered"
	}
	return "stored"
}

func credentialAlias(m *model, id config.CredentialID) string {
	if cc, ok := m.contextIndex.Credentials[id]; ok {
		return firstNonEmpty(cc.Alias, string(cc.ID))
	}
	return string(id)
}

func resourceContextAlias(m *model, id config.RegionScopeID) string {
	if rc, ok := m.contextIndex.RegionScopes[id]; ok {
		return firstNonEmpty(rc.Alias, string(rc.ID))
	}
	return string(id)
}

func groupContextAlias(m *model, id config.GroupScopeID) string {
	if group, ok := m.contextIndex.GroupScopes[id]; ok {
		return firstNonEmpty(group.Alias, string(group.ID))
	}
	return string(id)
}

func groupMemberSummary(m *model, group config.GroupScope) string {
	if len(group.RegionScopeIDs) == 0 {
		return "0 members"
	}
	names := make([]string, 0, len(group.RegionScopeIDs))
	for _, id := range group.RegionScopeIDs {
		names = append(names, resourceContextAlias(m, id))
	}
	return fmt.Sprintf("%d: %s", len(group.RegionScopeIDs), strings.Join(names, ", "))
}

func resourceContextAliases(m *model, ids []config.RegionScopeID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, resourceContextAlias(m, id))
	}
	return out
}
