package main

// EKS client accessor for the awsSession. Follows the origin-scope discipline
// from service-wave-design.md §2.6: the client is keyed by (creds, region) so
// an EKS cluster row browsed from one scope is always described through that
// scope's region client, never the active browser scope's client.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	ekssdk "github.com/aws/aws-sdk-go-v2/service/eks"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// eksClient returns the EKS SDK client for the current (creds, region),
// rebuilding and memoizing it only when those inputs change.
func (s *awsSession) eksClient() *ekssdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.eksSvc == nil || s.eksKey != key {
		opts := ekssdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "EKS")
		s.eksSvc = ekssdk.New(opts)
		s.eksKey = key
	}
	return s.eksSvc
}

// eksDescriber builds the production EKS describer for the current scope.
func (s *awsSession) eksDescriber() awsclient.EKSClusterDescriber {
	return awsclient.EKSClient{EKS: s.eksClient()}
}

// eksDescriberFromRuntime builds the describer for a resolved RegionScope
// runtime from its exported credentials + region. Unlike the sibling
// RegionRuntime accessors this is NOT memoized on the runtime (its client
// cache fields are owned by internal/app/contexts, fenced to another flow
// right now) — acceptable because the handoff issues exactly one
// DescribeCluster per launch, so there is no cache to warm.
func eksDescriberFromRuntime(rt *contexts.RegionRuntime) eksDescriberAPI {
	opts := ekssdk.Options{
		Region:      rt.Region(),
		Credentials: rt.Credentials(),
		RetryMode:   aws.RetryModeAdaptive,
	}
	applyBaseEndpoint(&opts.BaseEndpoint, "EKS")
	return awsclient.EKSClient{EKS: ekssdk.New(opts)}
}
