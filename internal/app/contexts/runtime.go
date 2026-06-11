package contexts

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	smsdk "github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	snssdk "github.com/aws/aws-sdk-go-v2/service/sns"
	sqssdk "github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/chucklehead-dev/a1s/internal/app/mutate"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

type CredentialIdentity struct {
	CredentialID config.CredentialID
	Provider     config.CredentialProviderKind
	AccountID    string
	AccountName  string
	RoleName     string
}

type CredentialResolution struct {
	Provider aws.CredentialsProvider
	Identity CredentialIdentity
	Config   aws.Config
}

type Resolver interface {
	ResolveCredential(context.Context, config.CredentialID) (CredentialResolution, error)
}

type Runtime struct {
	index    config.ScopeIndex
	resolver Resolver
	resolved map[config.RegionScopeID]*RegionRuntime
}

// Resolver exposes the runtime's credential resolver (the prompt flows
// submit challenges through it).
func (r *Runtime) Resolver() Resolver { return r.resolver }

// NewRegionRuntime builds a runtime for one region scope over an
// already-resolved credentials provider (the resolver path and test
// fixtures share it).
func NewRegionRuntime(rc config.RegionScope, creds aws.CredentialsProvider, identity CredentialIdentity) *RegionRuntime {
	return &RegionRuntime{Context: rc, creds: creds, Identity: identity}
}

// Credentials reports whether a credentials provider was resolved (tests
// assert resume built one without seeing the provider itself).
func (r *RegionRuntime) Credentials() aws.CredentialsProvider { return r.creds }

// ResetResolved drops every cached region runtime so the next access
// re-resolves with current credentials.
func (r *Runtime) ResetResolved() {
	r.resolved = map[config.RegionScopeID]*RegionRuntime{}
}

// ResolvedRegionRuntime returns the already-resolved runtime for id, if any
// (a read-only cache peek — it never resolves).
func (r *Runtime) ResolvedRegionRuntime(id config.RegionScopeID) (*RegionRuntime, bool) {
	rt, ok := r.resolved[id]
	return rt, ok
}

// Rebind swaps the scope index and drops the resolved cache (config changed).
func (r *Runtime) Rebind(index config.ScopeIndex) {
	r.index = index
	r.resolved = map[config.RegionScopeID]*RegionRuntime{}
}

func NewRuntime(index config.ScopeIndex, resolver Resolver) *Runtime {
	return &Runtime{
		index:    index,
		resolver: resolver,
		resolved: map[config.RegionScopeID]*RegionRuntime{},
	}
}

func (r *Runtime) ResourceContext(ctx context.Context, id config.RegionScopeID) (*RegionRuntime, error) {
	if got, ok := r.resolved[id]; ok {
		return got, nil
	}
	rc, ok := r.index.RegionScopes[id]
	if !ok {
		return nil, fmt.Errorf("region scope %q does not exist", id)
	}
	if r.resolver == nil {
		return nil, fmt.Errorf("credential resolver is not configured")
	}
	resolved, err := r.resolver.ResolveCredential(ctx, rc.CredentialID)
	if err != nil {
		return nil, fmt.Errorf("resolve credentials for region scope %q: %w", id, err)
	}
	if resolved.Provider == nil {
		return nil, fmt.Errorf("resolve credentials for region scope %q: no provider returned", id)
	}
	out := NewRegionRuntime(rc, resolved.Provider, resolved.Identity)
	r.resolved[id] = out
	return out, nil
}

func (r *Runtime) ResourceContextsForTarget(ctx context.Context, ref config.ScopeRef) ([]*RegionRuntime, error) {
	contexts, ok := r.index.RegionScopesForScope(ref)
	if !ok {
		return nil, fmt.Errorf("target %s cannot be resolved to region scopes", describeScopeRef(ref))
	}
	out := make([]*RegionRuntime, 0, len(contexts))
	for _, rc := range contexts {
		resolved, err := r.ResourceContext(ctx, rc.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, resolved)
	}
	return out, nil
}

type RegionRuntime struct {
	Context  config.RegionScope
	creds    aws.CredentialsProvider
	Identity CredentialIdentity

	cc        *cloudcontrol.Client
	ccKey     awsclient.ClientKey
	ccPrio    *cloudcontrol.Client
	ccPrioKey awsclient.ClientKey
	cfn       *cloudformation.Client
	cfnKey    awsclient.ClientKey
	cwl       *cloudwatchlogs.Client
	cwlKey    awsclient.ClientKey
	cw        *cloudwatch.Client
	cwKey     awsclient.ClientKey
	ct        *cloudtrail.Client
	ctKey     awsclient.ClientKey
	ssm       *ssm.Client
	ssmKey    awsclient.ClientKey
	lam       *lambda.Client
	lamKey    awsclient.ClientKey
	// --- SQS (service wave) ---
	sqsSvc *sqssdk.Client
	sqsKey awsclient.ClientKey
	// --- end SQS ---
	s3    *s3sdk.Client
	s3Key awsclient.ClientKey
	// --- Secrets Manager (service wave: value viewer) ---
	sm    *smsdk.Client
	smKey awsclient.ClientKey
	// --- end Secrets Manager ---
	// --- SNS (service wave: extras) ---
	snsSvc *snssdk.Client
	snsKey awsclient.ClientKey
	// --- end SNS ---
}

func (r *RegionRuntime) ID() config.RegionScopeID {
	return r.Context.ID
}

func (r *RegionRuntime) Alias() string {
	return r.Context.Alias
}

func (r *RegionRuntime) Region() string {
	return r.Context.Region
}

func (r *RegionRuntime) CredentialIdentity() CredentialIdentity {
	return r.Identity
}

func (r *RegionRuntime) ScopeKey() string {
	return string(r.Context.ID)
}

func (r *RegionRuntime) ccClient() *cloudcontrol.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.cc == nil || r.ccKey != key {
		opts := cloudcontrol.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDCONTROL")
		r.cc = cloudcontrol.New(opts)
		r.ccKey = key
	}
	return r.cc
}

func (r *RegionRuntime) ccPrioClient() *cloudcontrol.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.ccPrio == nil || r.ccPrioKey != key {
		opts := cloudcontrol.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDCONTROL")
		r.ccPrio = cloudcontrol.New(opts)
		r.ccPrioKey = key
	}
	return r.ccPrio
}

func (r *RegionRuntime) cfnClient() *cloudformation.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.cfn == nil || r.cfnKey != key {
		opts := cloudformation.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDFORMATION")
		r.cfn = cloudformation.New(opts)
		r.cfnKey = key
	}
	return r.cfn
}

func (r *RegionRuntime) cwlClient() *cloudwatchlogs.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.cwl == nil || r.cwlKey != key {
		opts := cloudwatchlogs.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDWATCH_LOGS")
		r.cwl = cloudwatchlogs.New(opts)
		r.cwlKey = key
	}
	return r.cwl
}

func (r *RegionRuntime) cwClient() *cloudwatch.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.cw == nil || r.cwKey != key {
		opts := cloudwatch.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDWATCH")
		r.cw = cloudwatch.New(opts)
		r.cwKey = key
	}
	return r.cw
}

func (r *RegionRuntime) ctClient() *cloudtrail.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.ct == nil || r.ctKey != key {
		opts := cloudtrail.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDTRAIL")
		r.ct = cloudtrail.New(opts)
		r.ctKey = key
	}
	return r.ct
}

func (r *RegionRuntime) ssmClient() *ssm.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.ssm == nil || r.ssmKey != key {
		opts := ssm.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "SSM")
		r.ssm = ssm.New(opts)
		r.ssmKey = key
	}
	return r.ssm
}

func (r *RegionRuntime) DetailGetter() fetch.DetailGetter {
	return awsclient.CCDetailGetter{CC: r.ccClient()}
}

func (r *RegionRuntime) PriorityDetailGetter() fetch.DetailGetter {
	return awsclient.CCDetailGetter{CC: r.ccPrioClient()}
}

func (r *RegionRuntime) TypeLister() awsclient.TypeLister {
	return awsclient.CFNTypeLister{CFN: r.cfnClient()}
}

func (r *RegionRuntime) ResourceLister() awsclient.ResourceLister {
	return awsclient.CCResourceLister{CC: r.ccClient()}
}

func (r *RegionRuntime) SchemaDescriber() awsclient.SchemaDescriber {
	return awsclient.CFNSchemaDescriber{CFN: r.cfnClient()}
}

func (r *RegionRuntime) Mutator() awsclient.ResourceMutator {
	return awsclient.CCResourceMutator{CC: r.ccClient(), NewIdempotencyToken: mutate.NewIdempotencyToken}
}

func (r *RegionRuntime) MutationWaiter() awsclient.MutationWaiter {
	return awsclient.CCMutationWaiter{CC: r.ccClient()}
}

func (r *RegionRuntime) LogEventsLister() awsclient.LogEventsLister {
	return awsclient.CWLLogEventsLister{Logs: r.cwlClient()}
}

func (r *RegionRuntime) TrailEventsLister() awsclient.TrailEventsLister {
	return awsclient.CTTrailEventsLister{CT: r.ctClient()}
}

func (r *RegionRuntime) LiveTailStarter() awsclient.LiveTailStarter {
	return awsclient.CWLLiveTailStarter{Logs: r.cwlClient(), Region: r.Context.Region, AccountID: r.Identity.AccountID}
}

func (r *RegionRuntime) MetricsGetter() awsclient.MetricsGetter {
	return awsclient.CWMetricsGetter{CW: r.cwClient()}
}

func (r *RegionRuntime) SSMSessions() awsclient.SSMSessionAPI {
	return awsclient.SSMSessionClient{SSM: r.ssmClient()}
}

func (r *RegionRuntime) lambdaClient() *lambda.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.lam == nil || r.lamKey != key {
		opts := lambda.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "LAMBDA")
		r.lam = lambda.New(opts)
		r.lamKey = key
	}
	return r.lam
}

func (r *RegionRuntime) LambdaInvoker() awsclient.LambdaInvoker {
	return awsclient.LambdaClient{Lambda: r.lambdaClient()}
}

// --- SQS (service wave) ---

func (r *RegionRuntime) sqsClient() *sqssdk.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.sqsSvc == nil || r.sqsKey != key {
		opts := sqssdk.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "SQS")
		r.sqsSvc = sqssdk.New(opts)
		r.sqsKey = key
	}
	return r.sqsSvc
}

func (r *RegionRuntime) SQSPoller() awsclient.SQSPoller {
	return awsclient.SQSClient{SQS: r.sqsClient()}
}

func (r *RegionRuntime) SQSConsumer() awsclient.SQSConsumer {
	return awsclient.SQSClient{SQS: r.sqsClient()}
}

func (r *RegionRuntime) SQSSender() awsclient.SQSSender {
	return awsclient.SQSClient{SQS: r.sqsClient()}
}

func (r *RegionRuntime) SQSRedriver() awsclient.SQSRedriver {
	return awsclient.SQSClient{SQS: r.sqsClient()}
}

// --- end SQS ---

// s3Client builds (and memoizes) the origin-scope S3 client for this runtime's
// region, mirroring lambdaClient. UsePathStyle matches the endpoint-override
// mock (path-style bucket addressing).
func (r *RegionRuntime) s3Client() *s3sdk.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.s3 == nil || r.s3Key != key {
		opts := s3sdk.Options{
			Region:       r.Context.Region,
			Credentials:  r.creds,
			RetryMode:    aws.RetryModeAdaptive,
			UsePathStyle: true,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "S3")
		r.s3 = s3sdk.New(opts)
		r.s3Key = key
	}
	return r.s3
}

// S3ObjectClient returns the origin-scope S3 client surface for this runtime so
// a bucket browsed under a group scope is serviced by its own region's client.
func (r *RegionRuntime) S3ObjectClient() awsclient.S3Client {
	c := r.s3Client()
	return awsclient.S3Adapter{Client: c, Presign: s3sdk.NewPresignClient(c)}
}

// --- SNS (service wave: extras) ---

func (r *RegionRuntime) snsClient() *snssdk.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.snsSvc == nil || r.snsKey != key {
		opts := snssdk.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "SNS")
		r.snsSvc = snssdk.New(opts)
		r.snsKey = key
	}
	return r.snsSvc
}

func (r *RegionRuntime) SNSPublisher() awsclient.SNSPublisher {
	return awsclient.SNSClient{SNS: r.snsClient()}
}

func (r *RegionRuntime) SNSTopicAttributer() awsclient.SNSTopicAttributer {
	return awsclient.SNSClient{SNS: r.snsClient()}
}

// --- end SNS ---

func describeScopeRef(ref config.ScopeRef) string {
	if ref.Kind == "" && ref.ID == "" {
		return "<empty>"
	}
	return fmt.Sprintf("%s/%s", ref.Kind, ref.ID)
}

// --- Secrets Manager (service wave: value viewer) ---

// secretsManagerClient builds (and memoizes) the origin-scope Secrets Manager
// client for this runtime's region, following the same pattern as sqsClient
// and s3Client.
func (r *RegionRuntime) secretsManagerClient() *smsdk.Client {
	key := awsclient.NewClientKey(r.creds, r.Context.Region)
	if r.sm == nil || r.smKey != key {
		opts := smsdk.Options{
			Region:      r.Context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "SECRETSMANAGER")
		r.sm = smsdk.New(opts)
		r.smKey = key
	}
	return r.sm
}

// SecretsValueFetcher returns the origin-scope Secrets Manager value fetcher
// for this runtime. Used by resolveForScope for multi-scope group browsing.
func (r *RegionRuntime) SecretsValueFetcher() awsclient.SecretsValueFetcher {
	return awsclient.SecretsClient{SM: r.secretsManagerClient()}
}

// --- end Secrets Manager ---
