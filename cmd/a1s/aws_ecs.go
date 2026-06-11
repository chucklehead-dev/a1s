package main

// ECS client accessor for the awsSession. Follows the origin-scope discipline
// from service-wave-design.md §2.6: the client is keyed by (creds, region) so
// an ECS service row browsed from one scope is always serviced through that
// scope's region client, never the active browser scope's client.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	ecssdk "github.com/aws/aws-sdk-go-v2/service/ecs"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ecsClient returns the ECS SDK client for the current (creds, region),
// rebuilding and memoizing it only when those inputs change.
func (s *awsSession) ecsClient() *ecssdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.ecsSvc == nil || s.ecsKey != key {
		opts := ecssdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "ECS")
		s.ecsSvc = ecssdk.New(opts)
		s.ecsKey = key
	}
	return s.ecsSvc
}

// ecsExecAPI builds the production ECS exec API for the current scope.
func (s *awsSession) ecsExecAPI() awsclient.ECSExecAPI {
	return awsclient.ECSClient{ECS: s.ecsClient()}
}
