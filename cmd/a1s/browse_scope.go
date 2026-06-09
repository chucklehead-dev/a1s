package main

import (
	"strings"

	"github.com/chucklehead-dev/a1s/internal/config"
)

const resourceContextScopePrefix = "resourceContext:"
const groupContextScopePrefix = "groupContext:"

// browseScope is the UI/session-cache identity of the scope currently being
// browsed. RegionScope and GroupScope keys are prefixed; opaque keys are
// accepted only when decoding older in-flight messages or test fixtures.
type browseScope struct {
	resourceContextID config.RegionScopeID
	groupContextID    config.GroupScopeID
	opaqueKey         string
}

func opaqueBrowseScope(scopeKey string) browseScope {
	return browseScope{opaqueKey: scopeKey}
}

func resourceContextBrowseScope(id config.RegionScopeID) browseScope {
	return browseScope{resourceContextID: id}
}

func groupContextBrowseScope(id config.GroupScopeID) browseScope {
	return browseScope{groupContextID: id}
}

func browseScopeFromCacheKey(key string) browseScope {
	if id, ok := strings.CutPrefix(key, resourceContextScopePrefix); ok {
		return resourceContextBrowseScope(config.RegionScopeID(id))
	}
	if id, ok := strings.CutPrefix(key, groupContextScopePrefix); ok {
		return groupContextBrowseScope(config.GroupScopeID(id))
	}
	return opaqueBrowseScope(key)
}

func (s browseScope) cacheKey() string {
	if s.resourceContextID != "" {
		return resourceContextScopePrefix + string(s.resourceContextID)
	}
	if s.groupContextID != "" {
		return groupContextScopePrefix + string(s.groupContextID)
	}
	return s.opaqueKey
}

func (s browseScope) empty() bool {
	return s.resourceContextID == "" && s.groupContextID == "" && s.opaqueKey == ""
}

func (s browseScope) withFallback(fallback browseScope) browseScope {
	if s.empty() {
		return fallback
	}
	return s
}

func (s browseScope) matches(other browseScope) bool {
	return s.cacheKey() == other.cacheKey()
}

type resourceRef struct {
	scope      browseScope
	identifier string
}

func (r resourceRef) withScopeFallback(fallback browseScope) resourceRef {
	r.scope = r.scope.withFallback(fallback)
	return r
}

func (r resourceRef) matches(other resourceRef) bool {
	return r.identifier == other.identifier && r.scope.matches(other.scope)
}

func (m *model) browseScope() browseScope {
	if m == nil {
		return browseScope{}
	}
	if m.browseRegionScopeID != "" {
		return resourceContextBrowseScope(m.browseRegionScopeID)
	}
	if m.activeGroupScopeID != "" {
		return groupContextBrowseScope(m.activeGroupScopeID)
	}
	return browseScope{}
}

func (m *model) browseScopeKey() string {
	return m.browseScope().cacheKey()
}

func (msg resourcesPageMsg) browseScope(m *model) browseScope {
	if !msg.targetScope.empty() {
		return msg.targetScope
	}
	if !msg.scope.empty() {
		return msg.scope
	}
	if msg.scopeKey != "" {
		return browseScopeFromCacheKey(msg.scopeKey)
	}
	if m != nil {
		return m.browseScope()
	}
	return browseScope{}
}

func (msg resourcesPageErrMsg) browseScope(m *model) browseScope {
	if !msg.targetScope.empty() {
		return msg.targetScope
	}
	if !msg.scope.empty() {
		return msg.scope
	}
	if msg.scopeKey != "" {
		return browseScopeFromCacheKey(msg.scopeKey)
	}
	if m != nil {
		return m.browseScope()
	}
	return browseScope{}
}

func (msg resourceDetailReadyMsg) resourceRef(m *model) resourceRef {
	scope := msg.scope
	if scope.empty() {
		if msg.scopeKey != "" {
			scope = browseScopeFromCacheKey(msg.scopeKey)
		} else if m != nil {
			scope = m.browseScope()
		}
	}
	return resourceRef{scope: scope, identifier: msg.identifier}
}
