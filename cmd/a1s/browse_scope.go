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

// browseStamp identifies the browse context a loader result was issued under:
// the generation, the resource type, and the browse-target scope. Async result
// messages embed it and their handlers guard with staleFor, so the stale-guard
// recipe in docs/ARCHITECTURE.md exists once as code instead of being re-derived
// per handler.
type browseStamp struct {
	gen      int
	typeName string
	// scope is the browse-target identity (the group scope for group loads, the
	// region scope otherwise). Producers whose results are not target-scoped —
	// streamed details patch rows by resourceRef — leave it empty, which skips
	// the scope check.
	scope browseScope
}

// currentStamp captures the live browse context a new loader should stamp its
// results with. Call it on the Update goroutine while BUILDING a command, never
// inside the command's goroutine (the model must not be read concurrently).
func (m *model) currentStamp() browseStamp {
	typeName := ""
	if m.aws != nil {
		typeName = m.aws.typeName
	}
	return browseStamp{gen: m.gen, typeName: typeName, scope: m.browseScope()}
}

// staleFor reports whether a result bearing this stamp must be dropped given
// the model's current browse context. gen is always checked; an empty typeName
// or scope skips that check (the result is a pure function of the remaining
// discriminators). Refresh keeps type/scope but bumps gen, so gen alone rejects
// a superseded load of the SAME type/scope. A typed stamp with no live session
// (m.aws == nil — the active context was deleted mid-flight) counts as stale.
func (s browseStamp) staleFor(m *model) bool {
	if s.gen != m.gen {
		return true
	}
	if s.typeName != "" && (m.aws == nil || s.typeName != m.aws.typeName) {
		return true
	}
	if !s.scope.empty() && !s.scope.matches(m.browseScope()) {
		return true
	}
	return false
}

// targetScope is the stamped browse-target scope, falling back to the current
// browse scope for messages whose producer did not know it.
func (s browseStamp) targetScope(m *model) browseScope {
	if !s.scope.empty() {
		return s.scope
	}
	if m != nil {
		return m.browseScope()
	}
	return browseScope{}
}

func (msg resourceDetailReadyMsg) resourceRef(m *model) resourceRef {
	scope := msg.scope
	if scope.empty() && m != nil {
		scope = m.browseScope()
	}
	return resourceRef{scope: scope, identifier: msg.identifier}
}
