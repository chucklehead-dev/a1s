package main

import (
	"charm.land/bubbles/v2/list"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"

	"github.com/aws/aws-sdk-go-v2/service/account"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

type accountLister = awsclient.AccountLister
type regionLister = awsclient.RegionLister
type typeLister = awsclient.TypeLister
type resourceLister = awsclient.ResourceLister
type schemaDescriber = awsclient.SchemaDescriber
type resourceMutator = awsclient.ResourceMutator
type mutationWaiter = awsclient.MutationWaiter
type logEventsLister = awsclient.LogEventsLister
type trailEventsLister = awsclient.TrailEventsLister
type liveTailStarter = awsclient.LiveTailStarter
type metricsGetter = awsclient.MetricsGetter
type ssmSessionAPI = awsclient.SSMSessionAPI
type lambdaInvokerAPI = awsclient.LambdaInvoker
type s3ObjectAPI = awsclient.S3Client

// --- ECS (ECS exec extra) ---
type ecsExecAPI = awsclient.ECSExecAPI

// --- end ECS ---

// --- EKS (service wave slice 6) ---
type eksDescriberAPI = awsclient.EKSClusterDescriber

// --- end EKS ---

// --- SQS (service wave) ---
type sqsPollerAPI = awsclient.SQSPoller
type sqsConsumerAPI = awsclient.SQSConsumer
type sqsSenderAPI = awsclient.SQSSender
type sqsRedriverAPI = awsclient.SQSRedriver

// --- end SQS ---

// --- Secrets Manager (service wave: value viewer) ---
type secretsValueFetcherAPI = awsclient.SecretsValueFetcher

// --- end Secrets Manager ---

// --- Stream sources wave: stack events + alarms ---
type stackEventsLister = awsclient.StackEventsLister
type alarmHistoryLister = awsclient.AlarmHistoryLister
type alarmCounterAPI = awsclient.AlarmCounter

// --- end stream sources wave ---
// --- SNS (service wave: extras) ---
type snsPublisherAPI = awsclient.SNSPublisher
type snsTopicAttributerAPI = awsclient.SNSTopicAttributer

// --- end SNS ---

func resourceTypeItems(types []awsclient.ResourceType) []list.Item {
	items := make([]list.Item, 0, len(types))
	for _, t := range types {
		items = append(items, resourceTypeItem{typeName: t.TypeName})
	}
	return items
}

func (s *awsSession) typeLister() typeLister {
	return awsclient.CFNTypeLister{CFN: s.cfnClient()}
}

func (s *awsSession) resourceLister() resourceLister {
	return awsclient.CCResourceLister{CC: s.ccClient()}
}

func (s *awsSession) schemaDescriber() schemaDescriber {
	return awsclient.CFNSchemaDescriber{CFN: s.cfnClient()}
}

func (s *awsSession) mutator() resourceMutator {
	return awsclient.CCResourceMutator{CC: s.ccClient(), NewIdempotencyToken: mutate.NewIdempotencyToken}
}

func (s *awsSession) mutationWaiter() mutationWaiter {
	return awsclient.CCMutationWaiter{CC: s.ccClient()}
}

func (s *awsSession) logEventsLister() logEventsLister {
	return awsclient.CWLLogEventsLister{Logs: s.cwlClient()}
}

func (s *awsSession) trailEventsLister() trailEventsLister {
	return awsclient.CTTrailEventsLister{CT: s.ctClient()}
}

func (s *awsSession) liveTailStarter() liveTailStarter {
	return awsclient.CWLLiveTailStarter{Logs: s.cwlClient(), Region: s.region, AccountID: s.accountID}
}

func (s *awsSession) metricsGetter() metricsGetter {
	return awsclient.CWMetricsGetter{CW: s.cwClient()}
}

func (s *awsSession) ssmSessions() ssmSessionAPI {
	return awsclient.SSMSessionClient{SSM: s.ssmClient()}
}

func (s *awsSession) lambdaInvoker() lambdaInvokerAPI {
	return awsclient.LambdaClient{Lambda: s.lambdaClient()}
}

// providers optionally overrides how the model constructs its AWS loaders. Each
// nil func falls back to the production awsSession accessor above, so the zero
// value reproduces production wiring exactly.
type providers struct {
	accounts  func(*contexts.SSOClient) accountLister
	regions   func(contexts.CredentialResolution) regionLister
	types     func(*awsSession) typeLister
	resources func(*awsSession) resourceLister
	schema    func(*awsSession) schemaDescriber
	mutator   func(*awsSession) resourceMutator
	waiter    func(*awsSession) mutationWaiter
	detail    func(*awsSession) fetch.DetailGetter
	logEvents func(*awsSession) logEventsLister
	trail     func(*awsSession) trailEventsLister
	liveTail  func(*awsSession) liveTailStarter
	metrics   func(*awsSession) metricsGetter
	ssm       func(*awsSession) ssmSessionAPI
	lambda    func(*awsSession) lambdaInvokerAPI
	// --- SQS (service wave) ---
	sqsPoller   func(*awsSession) sqsPollerAPI
	sqsConsumer func(*awsSession) sqsConsumerAPI
	sqsSender   func(*awsSession) sqsSenderAPI
	sqsRedriver func(*awsSession) sqsRedriverAPI
	// --- end SQS ---
	s3 func(*awsSession) s3ObjectAPI
	// --- Secrets Manager (service wave: value viewer) ---
	secretsFetcher func(*awsSession) secretsValueFetcherAPI
	// --- end Secrets Manager ---
	// --- SNS (service wave: extras) ---
	snsPublisher  func(*awsSession) snsPublisherAPI
	snsAttributer func(*awsSession) snsTopicAttributerAPI
	// --- end SNS ---
	// --- ECS (ECS exec extra) ---
	ecs func(*awsSession) ecsExecAPI
	// --- end ECS ---
	// --- Stream sources wave: stack events + alarms ---
	stackEvents  func(*awsSession) stackEventsLister
	alarmHistory func(*awsSession) alarmHistoryLister
	alarmCounter func(*awsSession) alarmCounterAPI
	// --- end stream sources wave ---
	// --- EKS (service wave slice 6) ---
	eks func(*awsSession) eksDescriberAPI
	// --- end EKS ---
}

func (m *model) accountLister(c *contexts.SSOClient) accountLister {
	if m.providers.accounts != nil {
		return m.providers.accounts(c)
	}
	return c.AccountLister()
}

func (m *model) regionListerForCredential(resolved contexts.CredentialResolution) regionLister {
	if m.providers.regions != nil {
		return m.providers.regions(resolved)
	}
	cfg := resolved.Config
	cfg.Credentials = resolved.Provider
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return awsclient.AccountRegionLister{Account: account.NewFromConfig(cfg)}
}

// resolveActive encodes the active-browse client-resolution ladder once:
// provider override → active RegionScope runtime → (groupRead only) the
// group's primary member → the session's own clients. groupRead marks client
// kinds a group browse may serve from its first member: type listing and
// schema description are region-agnostic reads, while resource listing,
// mutation, and the detail lanes must bind to a specific member scope (their
// callers route per-member through the ForScope resolvers instead).
func resolveActive[T any](m *model, override func(*awsSession) T, fromRuntime func(*contexts.RegionRuntime) T, fromSession func(*awsSession) T, groupRead bool) T {
	if override != nil {
		return override(m.aws)
	}
	if m.activeRegionScope != nil {
		return fromRuntime(m.activeRegionScope)
	}
	if groupRead {
		if member := m.primaryGroupMember(); member != nil {
			return fromRuntime(member)
		}
	}
	return fromSession(m.aws)
}

func (m *model) typeLister() typeLister {
	return resolveActive(m, m.providers.types, (*contexts.RegionRuntime).TypeLister, (*awsSession).typeLister, true)
}

func (m *model) resourceLister() resourceLister {
	return resolveActive(m, m.providers.resources, (*contexts.RegionRuntime).ResourceLister, (*awsSession).resourceLister, false)
}

func (m *model) schemaDescriber() schemaDescriber {
	return resolveActive(m, m.providers.schema, (*contexts.RegionRuntime).SchemaDescriber, (*awsSession).schemaDescriber, true)
}

func (m *model) mutator() resourceMutator {
	return resolveActive(m, m.providers.mutator, (*contexts.RegionRuntime).Mutator, (*awsSession).mutator, false)
}

func (m *model) mutationWaiter() mutationWaiter {
	return resolveActive(m, m.providers.waiter, (*contexts.RegionRuntime).MutationWaiter, (*awsSession).mutationWaiter, false)
}

func (m *model) detailGetter() fetch.DetailGetter {
	return resolveActive(m, m.providers.detail, (*contexts.RegionRuntime).DetailGetter, (*awsSession).detailGetter, false)
}

// priorityDetailGetter resolves the foreground (priority) detail lane's getter.
func (m *model) priorityDetailGetter() fetch.DetailGetter {
	return resolveActive(m, m.providers.detail, (*contexts.RegionRuntime).PriorityDetailGetter, (*awsSession).priorityDetailGetter, false)
}

func (m *model) logEventsLister() logEventsLister {
	return resolveActive(m, m.providers.logEvents, (*contexts.RegionRuntime).LogEventsLister, (*awsSession).logEventsLister, false)
}

func (m *model) trailEventsLister() trailEventsLister {
	return resolveActive(m, m.providers.trail, (*contexts.RegionRuntime).TrailEventsLister, (*awsSession).trailEventsLister, false)
}

func (m *model) liveTailStarter() liveTailStarter {
	return resolveActive(m, m.providers.liveTail, (*contexts.RegionRuntime).LiveTailStarter, (*awsSession).liveTailStarter, false)
}

func (m *model) metricsGetter() metricsGetter {
	return resolveActive(m, m.providers.metrics, (*contexts.RegionRuntime).MetricsGetter, (*awsSession).metricsGetter, false)
}

func (m *model) ssmSessions() ssmSessionAPI {
	return resolveActive(m, m.providers.ssm, (*contexts.RegionRuntime).SSMSessions, (*awsSession).ssmSessions, false)
}

func (m *model) lambdaInvoker() lambdaInvokerAPI {
	return resolveActive(m, m.providers.lambda, (*contexts.RegionRuntime).LambdaInvoker, (*awsSession).lambdaInvoker, false)
}

// --- SQS (service wave) ---
// These are fallback active-ladder methods for resolveForScope (zero-scope
// path). Unlike other cluster types SQS is never browsed group-wide so
// groupRead=false is correct. The test seam (providers.*) is also wired in
// for harness scenarios that need to drive SQS flows hermetically.

func (m *model) sqsPollerActive() sqsPollerAPI {
	return resolveActive(m, m.providers.sqsPoller, (*contexts.RegionRuntime).SQSPoller, (*awsSession).sqsPoller, false)
}

func (m *model) sqsConsumerActive() sqsConsumerAPI {
	return resolveActive(m, m.providers.sqsConsumer, (*contexts.RegionRuntime).SQSConsumer, (*awsSession).sqsConsumer, false)
}

func (m *model) sqsSenderActive() sqsSenderAPI {
	return resolveActive(m, m.providers.sqsSender, (*contexts.RegionRuntime).SQSSender, (*awsSession).sqsSender, false)
}

func (m *model) sqsRedriverActive() sqsRedriverAPI {
	return resolveActive(m, m.providers.sqsRedriver, (*contexts.RegionRuntime).SQSRedriver, (*awsSession).sqsRedriver, false)
}

// --- end SQS ---

func (m *model) s3ObjectClient() s3ObjectAPI {
	return resolveActive(m, m.providers.s3, (*contexts.RegionRuntime).S3ObjectClient, (*awsSession).s3ObjectClient, false)
}

// --- Secrets Manager (service wave: value viewer) ---

func (m *model) secretsValueFetcherActive() secretsValueFetcherAPI {
	return resolveActive(m, m.providers.secretsFetcher, (*contexts.RegionRuntime).SecretsValueFetcher, (*awsSession).secretsValueFetcher, false)
}

// --- end Secrets Manager ---
// --- SNS (service wave: extras) ---

func (m *model) snsPublisherActive() snsPublisherAPI {
	return resolveActive(m, m.providers.snsPublisher, (*contexts.RegionRuntime).SNSPublisher, (*awsSession).snsPublisher, false)
}

func (m *model) snsTopicAttributerActive() snsTopicAttributerAPI {
	return resolveActive(m, m.providers.snsAttributer, (*contexts.RegionRuntime).SNSTopicAttributer, (*awsSession).snsTopicAttributer, false)
}

// --- end SNS ---
// --- ECS (ECS exec extra) ---

func (m *model) ecsExecClient() ecsExecAPI {
	return resolveActive(m, m.providers.ecs, (*contexts.RegionRuntime).ECSExecClient, (*awsSession).ecsExecAPI, false)
}

// --- end ECS ---
// --- EKS (service wave slice 6) ---

func (m *model) eksDescriberActive() eksDescriberAPI {
	// eksDescriberFromRuntime (aws_eks.go) stands in for a RegionRuntime
	// accessor: the contexts package is fenced to another in-flight branch, so
	// the runtime client is built app-side from the runtime's exported
	// credentials + region (one DescribeCluster per handoff; no cache needed).
	return resolveActive(m, m.providers.eks, eksDescriberFromRuntime, (*awsSession).eksDescriber, false)
}

// --- end EKS ---

func (m *model) primaryGroupMember() *contexts.RegionRuntime {
	if len(m.activeGroupMembers) == 0 {
		return nil
	}
	return m.activeGroupMembers[0]
}
