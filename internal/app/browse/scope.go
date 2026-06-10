// Package browse owns the resource-browsing identity types: the scope being
// browsed, per-resource references, and the staleness stamp async results
// carry. The root model in cmd/a1s supplies the live browse context as a
// Snapshot value built on the Update goroutine.
package browse

import (
	"strings"

	"github.com/chucklehead-dev/a1s/internal/config"
)

const regionScopePrefix = "resourceContext:"
const groupScopePrefix = "groupContext:"

// Scope is the UI/session-cache identity of the scope currently being
// browsed. RegionScope and GroupScope keys are prefixed; opaque keys are
// accepted only when decoding older in-flight messages or test fixtures.
type Scope struct {
	RegionID  config.RegionScopeID
	GroupID   config.GroupScopeID
	OpaqueKey string
}

func OpaqueScope(scopeKey string) Scope {
	return Scope{OpaqueKey: scopeKey}
}

func RegionScope(id config.RegionScopeID) Scope {
	return Scope{RegionID: id}
}

func GroupScope(id config.GroupScopeID) Scope {
	return Scope{GroupID: id}
}

func ScopeFromCacheKey(key string) Scope {
	if id, ok := strings.CutPrefix(key, regionScopePrefix); ok {
		return RegionScope(config.RegionScopeID(id))
	}
	if id, ok := strings.CutPrefix(key, groupScopePrefix); ok {
		return GroupScope(config.GroupScopeID(id))
	}
	return OpaqueScope(key)
}

func (s Scope) CacheKey() string {
	if s.RegionID != "" {
		return regionScopePrefix + string(s.RegionID)
	}
	if s.GroupID != "" {
		return groupScopePrefix + string(s.GroupID)
	}
	return s.OpaqueKey
}

func (s Scope) Empty() bool {
	return s.RegionID == "" && s.GroupID == "" && s.OpaqueKey == ""
}

func (s Scope) WithFallback(fallback Scope) Scope {
	if s.Empty() {
		return fallback
	}
	return s
}

func (s Scope) Matches(other Scope) bool {
	return s.CacheKey() == other.CacheKey()
}

// Ref identifies one resource within a scope.
type Ref struct {
	Scope      Scope
	Identifier string
}

func (r Ref) WithScopeFallback(fallback Scope) Ref {
	r.Scope = r.Scope.WithFallback(fallback)
	return r
}

func (r Ref) Matches(other Ref) bool {
	return r.Identifier == other.Identifier && r.Scope.Matches(other.Scope)
}

// Snapshot is the live browse context, captured on the Update goroutine while
// BUILDING a command — never inside the command's goroutine (the model must
// not be read concurrently).
type Snapshot struct {
	Gen        int
	HasSession bool   // a session (active type/scope) is live
	TypeName   string // "" when no session
	Scope      Scope
}

// Stamp identifies the browse context a loader result was issued under: the
// generation, the resource type, and the browse-target scope. Async result
// messages embed it and their handlers guard with StaleFor, so the stale-guard
// recipe in docs/ARCHITECTURE.md exists once as code instead of being
// re-derived per handler.
type Stamp struct {
	Gen      int
	TypeName string
	// Scope is the browse-target identity (the group scope for group loads,
	// the region scope otherwise). Producers whose results are not
	// target-scoped — streamed details patch rows by Ref — leave it empty,
	// which skips the scope check.
	Scope Scope
}

// StaleFor reports whether a result bearing this stamp must be dropped given
// the snapshotted browse context. Gen is always checked; an empty TypeName or
// Scope skips that check (the result is a pure function of the remaining
// discriminators). Refresh keeps type/scope but bumps gen, so gen alone
// rejects a superseded load of the SAME type/scope. A typed stamp with no
// live session (the active context was deleted mid-flight) counts as stale.
func (s Stamp) StaleFor(snap Snapshot) bool {
	if s.Gen != snap.Gen {
		return true
	}
	if s.TypeName != "" && (!snap.HasSession || s.TypeName != snap.TypeName) {
		return true
	}
	if !s.Scope.Empty() && !s.Scope.Matches(snap.Scope) {
		return true
	}
	return false
}

// TargetScope is the stamped browse-target scope, falling back to the
// snapshot's current scope for messages whose producer did not know it.
func (s Stamp) TargetScope(snap Snapshot) Scope {
	if !s.Scope.Empty() {
		return s.Scope
	}
	return snap.Scope
}
