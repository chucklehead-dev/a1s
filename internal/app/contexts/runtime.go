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
	ecssdk "github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	smsdk "github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	snssdk "github.com/aws/aws-sdk-go-v2/service/sns"
	sqssdk "github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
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
	// --- ECS (ECS exec extra) ---
	ecsSvc *ecssdk.Client
	ecsKey awsclient.ClientKey
	// --- end ECS ---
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
