package contexts

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func tableRows(c *Component, h Host, kind TableKind) ([]table.Row, []config.ScopeRef) {
	switch kind {
	case TableCredentials:
		return credentialContextRows(c, h), nil
	case TableResources:
		return resourceTargetRows(c, h)
	case TableAliases:
		return resourceTypeAliasRows(c, h), nil
	case TableTypes:
		// The types table populates TypeRows directly in open(); base rows are
		// rendered by rebuildTypeRows, not through this path.
		return nil, nil
	default:
		return nil, nil
	}
}

// resourceTypeAliasRows returns one row per alias so individual aliases can be
// selected, edited, and deleted. Rows are sorted by type name then by alias so
// the display is stable across reloads.
func resourceTypeAliasRows(c *Component, h Host) []table.Row {
	type entry struct {
		alias    string
		typeName string
	}
	entries := make([]entry, 0, len(h.Config().ResourceTypeAliases))
	for alias, typeName := range h.Config().ResourceTypeAliases {
		if strings.TrimSpace(alias) == "" || strings.TrimSpace(typeName) == "" {
			continue
		}
		entries = append(entries, entry{alias: strings.TrimSpace(alias), typeName: typeName})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].typeName != entries[j].typeName {
			return entries[i].typeName < entries[j].typeName
		}
		return entries[i].alias < entries[j].alias
	})
	rows := make([]table.Row, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, table.Row{e.alias, e.typeName})
	}
	return rows
}

// aliasAtRow returns the alias token at the given table cursor position, or ""
// if the cursor is out of range.
func aliasAtRow(rows []table.Row, cursor int) string {
	if cursor < 0 || cursor >= len(rows) {
		return ""
	}
	return rows[cursor][0]
}

// typeAtRow returns the resource type at the given table cursor position, or ""
// if the cursor is out of range.
func typeAtRow(rows []table.Row, cursor int) string {
	if cursor < 0 || cursor >= len(rows) {
		return ""
	}
	return rows[cursor][1]
}

func credentialContextRows(c *Component, h Host) []table.Row {
	rows := make([]table.Row, 0, len(h.Config().Credentials))
	for _, cc := range h.Config().Credentials {
		rows = append(rows, table.Row{
			firstNonEmpty(cc.Alias, string(cc.ID)),
			string(cc.Provider),
			credentialContextParent(c, h, cc),
			credentialContextDetails(c, h, cc),
		})
	}
	return rows
}

func credentialContextParent(c *Component, h Host, cc config.Credential) string {
	switch cc.Provider {
	case config.CredentialProviderSSORole:
		if cc.SSORole != nil {
			return credentialAlias(c, h, cc.SSORole.RegistrationCredentialID)
		}
	case config.CredentialProviderAssumeRole:
		if cc.AssumeRole != nil {
			return credentialAlias(c, h, cc.AssumeRole.SourceCredentialID)
		}
	}
	return ""
}

func credentialContextDetails(c *Component, h Host, cc config.Credential) string {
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
		return strings.Join(NonEmpty([]string{
			"region " + cc.SSORegistration.Region,
			ssoCredentialStatus(c, h, cc.ID),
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
		return strings.Join(NonEmpty(parts), " | ")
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

func resourceTargetRows(c *Component, h Host) ([]table.Row, []config.ScopeRef) {
	rows := make([]table.Row, 0, len(h.Config().RegionScopes)+len(h.Config().GroupScopes))
	targets := make([]config.ScopeRef, 0, cap(rows))
	for _, rc := range h.Config().RegionScopes {
		rows = append(rows, table.Row{
			firstNonEmpty(rc.Alias, string(rc.ID)),
			"region",
			regionScopeAccountID(c, h, rc),
			rc.Region,
			credentialAlias(c, h, rc.CredentialID),
		})
		targets = append(targets, config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(rc.ID)})
	}
	for _, group := range h.Config().GroupScopes {
		rows = append(rows, table.Row{
			firstNonEmpty(group.Alias, string(group.ID)),
			"group",
			groupAccountIDSummary(c, h, group),
			groupRegionSummary(c, h, group),
			groupMemberSummary(c, h, group),
		})
		targets = append(targets, config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(group.ID)})
	}
	return rows, targets
}

func regionScopeAccountID(c *Component, h Host, rc config.RegionScope) string {
	if rt := h.RegionRuntime(rc.ID); rt != nil {
		if id := strings.TrimSpace(rt.CredentialIdentity().AccountID); id != "" {
			return id
		}
	}
	return credentialAccountID(c, h, rc.CredentialID)
}

func credentialAccountID(c *Component, h Host, id config.CredentialID) string {
	cc, ok := c.Index.Credentials[id]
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
			return AccountIDFromRoleARN(cc.AssumeRole.RoleARN)
		}
	}
	return ""
}

func groupAccountIDSummary(c *Component, h Host, group config.GroupScope) string {
	ids := make(map[string]struct{})
	for _, id := range group.RegionScopeIDs {
		if rc, ok := c.Index.RegionScopes[id]; ok {
			if accountID := regionScopeAccountID(c, h, rc); accountID != "" {
				ids[accountID] = struct{}{}
			}
		}
	}
	return countOrOnlyValue(ids, "accounts")
}

func groupRegionSummary(c *Component, h Host, group config.GroupScope) string {
	regions := make(map[string]struct{})
	for _, id := range group.RegionScopeIDs {
		if rc, ok := c.Index.RegionScopes[id]; ok && strings.TrimSpace(rc.Region) != "" {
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

func ssoCredentialStatus(c *Component, h Host, id config.CredentialID) string {
	if c.Creds.SSORegistrations == nil {
		return "none"
	}
	creds, ok := c.Creds.SSORegistrations[id]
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

// RegionScopeAlias resolves a region scope's display alias.
func (c *Component) RegionScopeAlias(id config.RegionScopeID) string {
	if rc, ok := c.Index.RegionScopes[id]; ok {
		return firstNonEmpty(rc.Alias, string(rc.ID))
	}
	return string(id)
}

// GroupScopeAlias resolves a group scope's display alias.
func (c *Component) GroupScopeAlias(id config.GroupScopeID) string {
	if group, ok := c.Index.GroupScopes[id]; ok {
		return firstNonEmpty(group.Alias, string(group.ID))
	}
	return string(id)
}

// CredentialAlias resolves a credential's display alias (falls back to ID).
func (c *Component) CredentialAlias(id config.CredentialID) string {
	if cc, ok := c.Index.Credentials[id]; ok {
		return firstNonEmpty(cc.Alias, string(cc.ID))
	}
	return string(id)
}

func credentialAlias(c *Component, h Host, id config.CredentialID) string {
	if cc, ok := c.Index.Credentials[id]; ok {
		return firstNonEmpty(cc.Alias, string(cc.ID))
	}
	return string(id)
}

func resourceContextAlias(c *Component, h Host, id config.RegionScopeID) string {
	if rc, ok := c.Index.RegionScopes[id]; ok {
		return firstNonEmpty(rc.Alias, string(rc.ID))
	}
	return string(id)
}

func groupContextAlias(c *Component, h Host, id config.GroupScopeID) string {
	if group, ok := c.Index.GroupScopes[id]; ok {
		return firstNonEmpty(group.Alias, string(group.ID))
	}
	return string(id)
}

func tagScopeAlias(c *Component, id config.TagScopeID) string {
	if ts, ok := c.Index.TagScopes[id]; ok {
		return firstNonEmpty(ts.Alias, string(ts.ID))
	}
	return string(id)
}

func groupMemberSummary(c *Component, h Host, group config.GroupScope) string {
	if len(group.RegionScopeIDs) == 0 {
		return "0 members"
	}
	names := make([]string, 0, len(group.RegionScopeIDs))
	for _, id := range group.RegionScopeIDs {
		names = append(names, resourceContextAlias(c, h, id))
	}
	return fmt.Sprintf("%d: %s", len(group.RegionScopeIDs), strings.Join(names, ", "))
}

func resourceContextAliases(c *Component, h Host, ids []config.RegionScopeID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, resourceContextAlias(c, h, id))
	}
	return out
}
