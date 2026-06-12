// Tag-scope indexing for the scope index in contexts.go: ScopeIndex calls
// indexTagScopes after region and group scopes so base references resolve,
// and indexScopeAliases folds tag aliases into the shared browse-target
// namespace.
package config

import (
	"fmt"
	"strings"
)

func (r ScopeRef) TagScopeID() (TagScopeID, bool) {
	if r.Kind != ScopeKindTag || r.ID == "" {
		return "", false
	}
	return TagScopeID(r.ID), true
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
