package main

import (
	"fmt"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

func (m *model) originForScope(scope browseScope) groupOrigin {
	if scope.resourceContextID != "" {
		if rt := m.resourceRuntimeByID(scope.resourceContextID); rt != nil {
			identity := rt.credentialIdentity()
			return groupOrigin{
				Context:   firstNonEmpty(rt.alias(), string(rt.id())),
				Identity:  credentialIdentityLabel(identity),
				AccountID: identity.AccountID,
				Region:    rt.region(),
			}
		}
		if rc, ok := m.contextIndex.RegionScopes[scope.resourceContextID]; ok {
			return groupOrigin{
				Context: firstNonEmpty(rc.Alias, string(rc.ID)),
				Region:  rc.Region,
			}
		}
		return groupOrigin{Context: string(scope.resourceContextID)}
	}
	if m.aws == nil {
		return groupOrigin{Context: scope.cacheKey()}
	}
	account := firstNonEmpty(m.aws.accountName, m.aws.accountID)
	identity := account
	if m.aws.roleName != "" && account != "" {
		identity = m.aws.roleName + " @ " + account
	} else if m.aws.roleName != "" {
		identity = m.aws.roleName
	}
	return groupOrigin{
		Context:   firstNonEmpty(m.aws.accountName, m.aws.accountID, scope.cacheKey()),
		Identity:  identity,
		AccountID: m.aws.accountID,
		Region:    m.aws.region,
	}
}

func (m *model) resourceRuntimeByID(id config.RegionScopeID) *resourceContextRuntime {
	if m.activeRegionScope != nil && m.activeRegionScope.id() == id {
		return m.activeRegionScope
	}
	for _, member := range m.activeGroupMembers {
		if member.id() == id {
			return member
		}
	}
	if m.contextRuntime != nil {
		if rt, ok := m.contextRuntime.resolved[id]; ok {
			return rt
		}
	}
	return nil
}

// resolveForScope encodes the row-scoped client-resolution policy once: a
// provider override wins; a RegionScope resolves through its runtime (error
// when unavailable); a GroupScope itself is never a per-resource client origin
// — rows carry their member RegionScope, so a group scope reaching here is a
// routing bug surfaced as an error (the historical message says "writable"
// because the write path hit it first; the detail lanes share it); an empty
// scope falls back to the active-browse ladder (resolveActive).
func resolveForScope[T any](m *model, scope browseScope, override func(*awsSession) T, fromRuntime func(*resourceContextRuntime) T, fallback func() T) (T, error) {
	var zero T
	if override != nil {
		return override(m.aws), nil
	}
	if id := scope.resourceContextID; id != "" {
		rt := m.resourceRuntimeByID(id)
		if rt == nil {
			return zero, fmt.Errorf("region scope %q is not available", id)
		}
		return fromRuntime(rt), nil
	}
	if scope.groupContextID != "" {
		return zero, fmt.Errorf("group scope %q is not a writable resource origin", scope.groupContextID)
	}
	return fallback(), nil
}

func (m *model) schemaDescriberForScope(scope browseScope) (schemaDescriber, error) {
	return resolveForScope(m, scope, m.providers.schema, (*resourceContextRuntime).schemaDescriber, m.schemaDescriber)
}

func (m *model) mutatorForScope(scope browseScope) (resourceMutator, error) {
	return resolveForScope(m, scope, m.providers.mutator, (*resourceContextRuntime).mutator, m.mutator)
}

func (m *model) mutationWaiterForScope(scope browseScope) (mutationWaiter, error) {
	return resolveForScope(m, scope, m.providers.waiter, (*resourceContextRuntime).mutationWaiter, m.mutationWaiter)
}

func (m *model) detailGetterForScope(scope browseScope) (fetch.DetailGetter, error) {
	return resolveForScope(m, scope, m.providers.detail, (*resourceContextRuntime).detailGetter, m.detailGetter)
}

func (m *model) priorityDetailGetterForScope(scope browseScope) (fetch.DetailGetter, error) {
	return resolveForScope(m, scope, m.providers.detail, (*resourceContextRuntime).priorityDetailGetter, m.priorityDetailGetter)
}

func (m *model) detailRequestForRef(ref resourceRef, priority bool) (fetch.DetailRequest, error) {
	ref = ref.withScopeFallback(m.browseScope())
	if m.aws == nil {
		return fetch.DetailRequest{}, fmt.Errorf("resource type is not configured")
	}
	var (
		getter fetch.DetailGetter
		err    error
	)
	if m.activeGroupScopeID != "" || ref.scope.groupContextID != "" || m.providers.detail != nil {
		if priority {
			getter, err = m.priorityDetailGetterForScope(ref.scope)
		} else {
			getter, err = m.detailGetterForScope(ref.scope)
		}
		if err != nil {
			return fetch.DetailRequest{}, err
		}
	}
	return fetch.DetailRequest{
		Scope:      ref.scope.cacheKey(),
		TypeName:   m.aws.typeName,
		Identifier: ref.identifier,
		Getter:     getter,
		RateKey:    m.detailRateKeyForScope(ref.scope),
	}, nil
}

func (m *model) detailRateKeyForScope(scope browseScope) fetch.RateKey {
	scope = scope.withFallback(m.browseScope())
	if id := scope.resourceContextID; id != "" {
		if rt := m.resourceRuntimeByID(id); rt != nil {
			return fetch.RateKey{
				Credential: string(rt.context.CredentialID),
				Region:     rt.region(),
				Scope:      scope.cacheKey(),
			}
		}
		if rc, ok := m.contextIndex.RegionScopes[id]; ok {
			return fetch.RateKey{
				Credential: string(rc.CredentialID),
				Region:     rc.Region,
				Scope:      scope.cacheKey(),
			}
		}
	}
	if m.activeRegionScope != nil {
		return fetch.RateKey{
			Credential: string(m.activeRegionScope.context.CredentialID),
			Region:     m.activeRegionScope.region(),
			Scope:      scope.cacheKey(),
		}
	}
	return fetch.RateKey{Scope: scope.cacheKey()}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
