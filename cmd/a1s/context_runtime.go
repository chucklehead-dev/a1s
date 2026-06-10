package main

import (
	"context"
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/mutate"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

type credentialIdentity struct {
	CredentialID config.CredentialID
	Provider     config.CredentialProviderKind
	AccountID    string
	AccountName  string
	RoleName     string
}

type credentialResolution struct {
	Provider aws.CredentialsProvider
	Identity credentialIdentity
	Config   aws.Config
}

type credentialResolver interface {
	ResolveCredential(context.Context, config.CredentialID) (credentialResolution, error)
}

type contextRuntime struct {
	index    config.ScopeIndex
	resolver credentialResolver
	resolved map[config.RegionScopeID]*resourceContextRuntime
}

func newContextRuntime(index config.ScopeIndex, resolver credentialResolver) *contextRuntime {
	return &contextRuntime{
		index:    index,
		resolver: resolver,
		resolved: map[config.RegionScopeID]*resourceContextRuntime{},
	}
}

func (r *contextRuntime) resourceContext(ctx context.Context, id config.RegionScopeID) (*resourceContextRuntime, error) {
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
	out := &resourceContextRuntime{
		context:  rc,
		creds:    resolved.Provider,
		identity: resolved.Identity,
	}
	r.resolved[id] = out
	return out, nil
}

func (r *contextRuntime) resourceContextsForTarget(ctx context.Context, ref config.ScopeRef) ([]*resourceContextRuntime, error) {
	contexts, ok := r.index.RegionScopesForScope(ref)
	if !ok {
		return nil, fmt.Errorf("target %s cannot be resolved to region scopes", describeScopeRef(ref))
	}
	out := make([]*resourceContextRuntime, 0, len(contexts))
	for _, rc := range contexts {
		resolved, err := r.resourceContext(ctx, rc.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, resolved)
	}
	return out, nil
}

type resourceContextRuntime struct {
	context  config.RegionScope
	creds    aws.CredentialsProvider
	identity credentialIdentity

	cc        *cloudcontrol.Client
	ccKey     clientKey
	ccPrio    *cloudcontrol.Client
	ccPrioKey clientKey
	cfn       *cloudformation.Client
	cfnKey    clientKey
}

func (r *resourceContextRuntime) id() config.RegionScopeID {
	return r.context.ID
}

func (r *resourceContextRuntime) alias() string {
	return r.context.Alias
}

func (r *resourceContextRuntime) region() string {
	return r.context.Region
}

func (r *resourceContextRuntime) credentialIdentity() credentialIdentity {
	return r.identity
}

func (r *resourceContextRuntime) scopeKey() string {
	return string(r.context.ID)
}

func (r *resourceContextRuntime) ccClient() *cloudcontrol.Client {
	key := newClientKey(r.creds, r.context.Region)
	if r.cc == nil || r.ccKey != key {
		opts := cloudcontrol.Options{
			Region:      r.context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDCONTROL")
		r.cc = cloudcontrol.New(opts)
		r.ccKey = key
	}
	return r.cc
}

func (r *resourceContextRuntime) ccPrioClient() *cloudcontrol.Client {
	key := newClientKey(r.creds, r.context.Region)
	if r.ccPrio == nil || r.ccPrioKey != key {
		opts := cloudcontrol.Options{
			Region:      r.context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDCONTROL")
		r.ccPrio = cloudcontrol.New(opts)
		r.ccPrioKey = key
	}
	return r.ccPrio
}

func (r *resourceContextRuntime) cfnClient() *cloudformation.Client {
	key := newClientKey(r.creds, r.context.Region)
	if r.cfn == nil || r.cfnKey != key {
		opts := cloudformation.Options{
			Region:      r.context.Region,
			Credentials: r.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDFORMATION")
		r.cfn = cloudformation.New(opts)
		r.cfnKey = key
	}
	return r.cfn
}

func (r *resourceContextRuntime) detailGetter() fetch.DetailGetter {
	return ccDetailGetter{CC: r.ccClient()}
}

func (r *resourceContextRuntime) priorityDetailGetter() fetch.DetailGetter {
	return ccDetailGetter{CC: r.ccPrioClient()}
}

func (r *resourceContextRuntime) typeLister() typeLister {
	return awsclient.CFNTypeLister{CFN: r.cfnClient()}
}

func (r *resourceContextRuntime) resourceLister() resourceLister {
	return awsclient.CCResourceLister{CC: r.ccClient()}
}

func (r *resourceContextRuntime) schemaDescriber() schemaDescriber {
	return awsclient.CFNSchemaDescriber{CFN: r.cfnClient()}
}

func (r *resourceContextRuntime) mutator() resourceMutator {
	return awsclient.CCResourceMutator{CC: r.ccClient(), NewIdempotencyToken: mutate.NewIdempotencyToken}
}

func (r *resourceContextRuntime) mutationWaiter() mutationWaiter {
	return awsclient.CCMutationWaiter{CC: r.ccClient()}
}

func describeScopeRef(ref config.ScopeRef) string {
	if ref.Kind == "" && ref.ID == "" {
		return "<empty>"
	}
	return fmt.Sprintf("%s/%s", ref.Kind, ref.ID)
}
