package main

import (
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

func (m *model) originForScope(scope browseScope) groupOrigin {
	if scope.RegionID != "" {
		if rt := m.resourceRuntimeByID(scope.RegionID); rt != nil {
			identity := rt.CredentialIdentity()
			return groupOrigin{
				Context:   firstNonEmpty(rt.Alias(), string(rt.ID())),
				Identity:  credentialIdentityLabel(identity),
				AccountID: identity.AccountID,
				Region:    rt.Region(),
			}
		}
		if rc, ok := m.contexts.Index.RegionScopes[scope.RegionID]; ok {
			return groupOrigin{
				Context: firstNonEmpty(rc.Alias, string(rc.ID)),
				Region:  rc.Region,
			}
		}
		return groupOrigin{Context: string(scope.RegionID)}
	}
	if m.aws == nil {
		return groupOrigin{Context: scope.CacheKey()}
	}
	account := firstNonEmpty(m.aws.accountName, m.aws.accountID)
	identity := account
	if m.aws.roleName != "" && account != "" {
		identity = m.aws.roleName + " @ " + account
	} else if m.aws.roleName != "" {
		identity = m.aws.roleName
	}
	return groupOrigin{
		Context:   firstNonEmpty(m.aws.accountName, m.aws.accountID, scope.CacheKey()),
		Identity:  identity,
		AccountID: m.aws.accountID,
		Region:    m.aws.region,
	}
}

func (m *model) resourceRuntimeByID(id config.RegionScopeID) *contexts.RegionRuntime {
	if m.activeRegionScope != nil && m.activeRegionScope.ID() == id {
		return m.activeRegionScope
	}
	for _, member := range m.activeGroupMembers {
		if member.ID() == id {
			return member
		}
	}
	if m.contexts.Runtime != nil {
		if rt, ok := m.contexts.Runtime.ResolvedRegionRuntime(id); ok {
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
func resolveForScope[T any](m *model, scope browseScope, override func(*awsSession) T, fromRuntime func(*contexts.RegionRuntime) T, fallback func() T) (T, error) {
	var zero T
	if override != nil {
		return override(m.aws), nil
	}
	if id := scope.RegionID; id != "" {
		rt := m.resourceRuntimeByID(id)
		if rt == nil {
			return zero, fmt.Errorf("region scope %q is not available", id)
		}
		return fromRuntime(rt), nil
	}
	if scope.GroupID != "" {
		return zero, fmt.Errorf("group scope %q is not a writable resource origin", scope.GroupID)
	}
	return fallback(), nil
}

func (m *model) schemaDescriberForScope(scope browseScope) (schemaDescriber, error) {
	return resolveForScope(m, scope, m.providers.schema, (*contexts.RegionRuntime).SchemaDescriber, m.schemaDescriber)
}

func (m *model) mutatorForScope(scope browseScope) (resourceMutator, error) {
	return resolveForScope(m, scope, m.providers.mutator, (*contexts.RegionRuntime).Mutator, m.mutator)
}

func (m *model) mutationWaiterForScope(scope browseScope) (mutationWaiter, error) {
	return resolveForScope(m, scope, m.providers.waiter, (*contexts.RegionRuntime).MutationWaiter, m.mutationWaiter)
}

func (m *model) detailGetterForScope(scope browseScope) (fetch.DetailGetter, error) {
	return resolveForScope(m, scope, m.providers.detail, (*contexts.RegionRuntime).DetailGetter, m.detailGetter)
}

// resourceListerForScope resolves the ListResources client for a row's origin
// scope (group rows list through their member region, never the group itself).
// The related-overlay list-scan fallback uses it to page the target type in
// the source row's scope while matching a secondary-key value.
func (m *model) resourceListerForScope(scope browseScope) (resourceLister, error) {
	return resolveForScope(m, scope, m.providers.resources, (*contexts.RegionRuntime).ResourceLister, m.resourceLister)
}

func (m *model) priorityDetailGetterForScope(scope browseScope) (fetch.DetailGetter, error) {
	return resolveForScope(m, scope, m.providers.detail, (*contexts.RegionRuntime).PriorityDetailGetter, m.priorityDetailGetter)
}

func (m *model) logEventsListerForScope(scope browseScope) (logEventsLister, error) {
	return resolveForScope(m, scope, m.providers.logEvents, (*contexts.RegionRuntime).LogEventsLister, m.logEventsLister)
}

func (m *model) trailEventsListerForScope(scope browseScope) (trailEventsLister, error) {
	return resolveForScope(m, scope, m.providers.trail, (*contexts.RegionRuntime).TrailEventsLister, m.trailEventsLister)
}

func (m *model) liveTailStarterForScope(scope browseScope) (liveTailStarter, error) {
	return resolveForScope(m, scope, m.providers.liveTail, (*contexts.RegionRuntime).LiveTailStarter, m.liveTailStarter)
}

func (m *model) metricsGetterForScope(scope browseScope) (metricsGetter, error) {
	return resolveForScope(m, scope, m.providers.metrics, (*contexts.RegionRuntime).MetricsGetter, m.metricsGetter)
}

func (m *model) ssmSessionsForScope(scope browseScope) (ssmSessionAPI, error) {
	return resolveForScope(m, scope, m.providers.ssm, (*contexts.RegionRuntime).SSMSessions, m.ssmSessions)
}

func (m *model) lambdaInvokerForScope(scope browseScope) (lambdaInvokerAPI, error) {
	return resolveForScope(m, scope, m.providers.lambda, (*contexts.RegionRuntime).LambdaInvoker, m.lambdaInvoker)
}

// --- SQS (service wave) ---

func (m *model) sqsPollerForScope(scope browseScope) (sqsPollerAPI, error) {
	return resolveForScope(m, scope, m.providers.sqsPoller, (*contexts.RegionRuntime).SQSPoller, m.sqsPollerActive)
}

func (m *model) sqsConsumerForScope(scope browseScope) (sqsConsumerAPI, error) {
	return resolveForScope(m, scope, m.providers.sqsConsumer, (*contexts.RegionRuntime).SQSConsumer, m.sqsConsumerActive)
}

func (m *model) sqsSenderForScope(scope browseScope) (sqsSenderAPI, error) {
	return resolveForScope(m, scope, m.providers.sqsSender, (*contexts.RegionRuntime).SQSSender, m.sqsSenderActive)
}

func (m *model) sqsRedriverForScope(scope browseScope) (sqsRedriverAPI, error) {
	return resolveForScope(m, scope, m.providers.sqsRedriver, (*contexts.RegionRuntime).SQSRedriver, m.sqsRedriverActive)
}

// --- end SQS ---

// s3ObjectClientForScope resolves the S3 object-browser client through the row's
// origin scope (group rows browse through their member region, never the group),
// so a bucket from one region is always serviced by that region's client.
func (m *model) s3ObjectClientForScope(scope browseScope) (s3ObjectAPI, error) {
	return resolveForScope(m, scope, m.providers.s3, (*contexts.RegionRuntime).S3ObjectClient, m.s3ObjectClient)
}

// --- Secrets Manager (service wave: value viewer) ---

func (m *model) secretsValueFetcherForScope(scope browseScope) (secretsValueFetcherAPI, error) {
	return resolveForScope(m, scope, m.providers.secretsFetcher, (*contexts.RegionRuntime).SecretsValueFetcher, m.secretsValueFetcherActive)
}

// --- end Secrets Manager ---
// --- SNS (service wave: extras) ---

func (m *model) snsPublisherForScope(scope browseScope) (snsPublisherAPI, error) {
	return resolveForScope(m, scope, m.providers.snsPublisher, (*contexts.RegionRuntime).SNSPublisher, m.snsPublisherActive)
}

func (m *model) snsTopicAttributerForScope(scope browseScope) (snsTopicAttributerAPI, error) {
	return resolveForScope(m, scope, m.providers.snsAttributer, (*contexts.RegionRuntime).SNSTopicAttributer, m.snsTopicAttributerActive)
}

// --- end SNS ---

func (m *model) detailRequestForRef(ref resourceRef, priority bool) (fetch.DetailRequest, error) {
	ref = ref.WithScopeFallback(m.browseScope())
	if m.aws == nil {
		return fetch.DetailRequest{}, fmt.Errorf("resource type is not configured")
	}
	var (
		getter fetch.DetailGetter
		err    error
	)
	if m.activeGroupScopeID != "" || ref.Scope.GroupID != "" || m.providers.detail != nil {
		if priority {
			getter, err = m.priorityDetailGetterForScope(ref.Scope)
		} else {
			getter, err = m.detailGetterForScope(ref.Scope)
		}
		if err != nil {
			return fetch.DetailRequest{}, err
		}
	}
	return fetch.DetailRequest{
		Scope:      ref.Scope.CacheKey(),
		TypeName:   m.aws.typeName,
		Identifier: ref.Identifier,
		Getter:     getter,
		RateKey:    m.detailRateKeyForScope(ref.Scope),
	}, nil
}

func (m *model) detailRateKeyForScope(scope browseScope) fetch.RateKey {
	scope = scope.WithFallback(m.browseScope())
	if id := scope.RegionID; id != "" {
		if rt := m.resourceRuntimeByID(id); rt != nil {
			return fetch.RateKey{
				Credential: string(rt.Context.CredentialID),
				Region:     rt.Region(),
				Scope:      scope.CacheKey(),
			}
		}
		if rc, ok := m.contexts.Index.RegionScopes[id]; ok {
			return fetch.RateKey{
				Credential: string(rc.CredentialID),
				Region:     rc.Region,
				Scope:      scope.CacheKey(),
			}
		}
	}
	if m.activeRegionScope != nil {
		return fetch.RateKey{
			Credential: string(m.activeRegionScope.Context.CredentialID),
			Region:     m.activeRegionScope.Region(),
			Scope:      scope.CacheKey(),
		}
	}
	return fetch.RateKey{Scope: scope.CacheKey()}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// --- ECS (ECS exec extra) ---

func (m *model) ecsExecClientForScope(scope browseScope) (ecsExecAPI, error) {
	return resolveForScope(m, scope, m.providers.ecs, (*contexts.RegionRuntime).ECSExecClient, m.ecsExecClient)
}

// --- end ECS ---
// --- EKS (service wave slice 6) ---

// eksDescriberForScope resolves the DescribeCluster client through the row's
// origin scope (group rows describe through their member region, never the
// group), so a cluster from one region always gets that region's kubeconfig.
func (m *model) eksDescriberForScope(scope browseScope) (eksDescriberAPI, error) {
	return resolveForScope(m, scope, m.providers.eks, eksDescriberFromRuntime, m.eksDescriberActive)
}

// --- end EKS ---
