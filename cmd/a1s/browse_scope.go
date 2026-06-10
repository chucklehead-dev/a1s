package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// The browse identity types live in internal/app/browse; these aliases keep
// the package-local vocabulary. The model-coupled accessors below build the
// package's Snapshot value on the Update goroutine.
type browseScope = browse.Scope

type resourceRef = browse.Ref

type browseStamp = browse.Stamp

func opaqueBrowseScope(scopeKey string) browseScope { return browse.OpaqueScope(scopeKey) }

func resourceContextBrowseScope(id config.RegionScopeID) browseScope { return browse.RegionScope(id) }

func groupContextBrowseScope(id config.GroupScopeID) browseScope { return browse.GroupScope(id) }

func browseScopeFromCacheKey(key string) browseScope { return browse.ScopeFromCacheKey(key) }

func (m *model) browseScope() browseScope {
	if m == nil {
		return browseScope{}
	}
	if m.browseRegionScopeID != "" {
		return browse.RegionScope(m.browseRegionScopeID)
	}
	if m.activeGroupScopeID != "" {
		return browse.GroupScope(m.activeGroupScopeID)
	}
	return browseScope{}
}

func (m *model) browseScopeKey() string {
	return m.browseScope().CacheKey()
}

// browseSnapshot captures the live browse context for stale-guarding. Call it
// on the Update goroutine while BUILDING a command, never inside the command's
// goroutine (the model must not be read concurrently).
func (m *model) browseSnapshot() browse.Snapshot {
	typeName := ""
	if m.aws != nil {
		typeName = m.aws.typeName
	}
	return browse.Snapshot{
		Gen:        m.gen,
		HasSession: m.aws != nil,
		TypeName:   typeName,
		Scope:      m.browseScope(),
	}
}

// currentStamp captures the live browse context a new loader should stamp its
// results with. Update-goroutine-only, like browseSnapshot.
func (m *model) currentStamp() browseStamp {
	snap := m.browseSnapshot()
	return browseStamp{Gen: snap.Gen, TypeName: snap.TypeName, Scope: snap.Scope}
}

func (msg resourceDetailReadyMsg) resourceRef(m *model) resourceRef {
	scope := msg.scope
	if scope.Empty() && m != nil {
		scope = m.browseScope()
	}
	return resourceRef{Scope: scope, Identifier: msg.identifier}
}
