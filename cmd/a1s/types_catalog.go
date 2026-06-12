package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
)

// TypeCatalog assembles the `types` table rows from already-cached data — it
// issues NO AWS calls. Names come from the global public type list; mutability
// and operations derive from each type's cached CloudFormation ProvisioningType
// (the same signal the create block and edit warning use); description/status
// come from the on-disk type-description cache when a DescribeType for that type
// has already landed (blank otherwise). EnabledInScope marks whether the type is
// enabled anywhere in the active scope (the union across a group's members),
// which drives the table's Faint rendering; ScopeActive is false when no scope
// is active, so nothing is faint then.
func (m *model) TypeCatalog() []contexts.TypeRow {
	return m.typeCatalogFromNames(m.globalTypeNames())
}

// typeCatalogFromNames assembles catalogue rows for an explicit name list. It is
// the testable core of TypeCatalog (which supplies the global type list).
func (m *model) typeCatalogFromNames(names []string) []contexts.TypeRow {
	enabled := m.enabledTypeSet()
	scopeActive := m.scopeActive()
	rows := make([]contexts.TypeRow, 0, len(names))
	for _, name := range names {
		row := contexts.TypeRow{
			Name:        name,
			ScopeActive: scopeActive,
		}
		if scopeActive {
			_, row.EnabledInScope = enabled[name]
		}
		if m.typeStore != nil {
			if d, ok := m.typeStore.Get(name); ok {
				row.ProvisioningType = d.ProvisioningType
				row.Description = d.Description
				row.Status = d.DeprecatedStatus
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// globalTypeNames returns the full known public type-name list from the scope
// cache (empty when the cache is unwired or unpopulated — e.g. before any scope
// has been opened this machine).
func (m *model) globalTypeNames() []string {
	if m.scopeStore == nil {
		return nil
	}
	names, ok := m.scopeStore.GetGlobalTypes()
	if !ok {
		return nil
	}
	return names
}

// enabledTypeSet is the set of type names enabled somewhere in the active scope.
// It prefers the in-memory per-scope cache (the freshest, already a union for a
// group) and falls back to the persistent per-(account,region) lists unioned
// across the active scope's member regions.
func (m *model) enabledTypeSet() map[string]struct{} {
	out := make(map[string]struct{})
	if !m.scopeActive() {
		return out
	}
	if items, ok := m.typeCache[m.browseScopeKey()]; ok {
		for _, item := range items {
			if rt, ok := item.(resourceTypeItem); ok {
				out[rt.typeName] = struct{}{}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, accReg := range m.activeScopeAccountRegions() {
		if m.scopeStore == nil {
			break
		}
		if names, ok := m.scopeStore.GetTypes(accReg.accountID, accReg.region); ok {
			for _, name := range names {
				out[name] = struct{}{}
			}
		}
	}
	return out
}

// accountRegion pairs an account id with a region for per-scope type lookups.
type accountRegion struct {
	accountID string
	region    string
}

// activeScopeAccountRegions enumerates the (account, region) pairs of the active
// scope: one for a region scope, one per member for a group scope.
func (m *model) activeScopeAccountRegions() []accountRegion {
	if m.activeRegionScope != nil {
		return []accountRegion{{
			accountID: m.activeRegionScope.CredentialIdentity().AccountID,
			region:    m.activeRegionScope.Context.Region,
		}}
	}
	out := make([]accountRegion, 0, len(m.activeGroupMembers))
	for _, member := range m.activeGroupMembers {
		if member == nil {
			continue
		}
		out = append(out, accountRegion{
			accountID: member.CredentialIdentity().AccountID,
			region:    member.Context.Region,
		})
	}
	return out
}
