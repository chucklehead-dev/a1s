package main

// CloudFormation stack-events client wiring (stream sources wave): the lazy
// session accessor and the per-scope resolver behind the stack-events drill
// (enter on an AWS::CloudFormation::Stack row). Group rows resolve through
// their member region runtime, never the group — the origin-scope
// discipline the trail/logs sources follow.
//
// The CloudFormation client is the SAME memoized client the schema/type
// reads use: the session side reuses s.cfnClient(); the runtime side
// recovers the runtime's memoized client through its SchemaDescriber adapter
// (a concrete awsclient.CFNSchemaDescriber), falling back to a
// runtime-equivalent construction only if that adapter shape ever changes.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// stackEventsLister builds the production stack-events lister for the
// session's current (creds, region).
func (s *awsSession) stackEventsLister() stackEventsLister {
	return awsclient.CFNStackEventsLister{CFN: s.cfnClient()}
}

// stackEventsListerFromRuntime adapts one member region runtime.
func stackEventsListerFromRuntime(rt *contexts.RegionRuntime) stackEventsLister {
	return awsclient.CFNStackEventsLister{CFN: cfnClientFromRuntime(rt)}
}

// cfnClientFromRuntime recovers the runtime's memoized CloudFormation client
// through the concrete SchemaDescriber adapter; the defensive arm mirrors
// the runtime's own client construction (adaptive retries + the endpoint
// override seam) so behavior is identical either way.
func cfnClientFromRuntime(rt *contexts.RegionRuntime) *cloudformation.Client {
	if d, ok := rt.SchemaDescriber().(awsclient.CFNSchemaDescriber); ok {
		return d.CFN
	}
	opts := cloudformation.Options{
		Region:      rt.Region(),
		Credentials: rt.Credentials(),
		RetryMode:   aws.RetryModeAdaptive,
	}
	awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDFORMATION")
	return cloudformation.New(opts)
}

// stackEventsListerActive resolves through the active-browse ladder
// (provider override → active region runtime → session) for rows whose ref
// carries no explicit scope.
func (m *model) stackEventsListerActive() stackEventsLister {
	return resolveActive(m, m.providers.stackEvents, stackEventsListerFromRuntime, (*awsSession).stackEventsLister, false)
}

// stackEventsListerForScope resolves the lister for a row's origin scope
// (group rows fetch through their member region, never the group).
func (m *model) stackEventsListerForScope(scope browseScope) (stackEventsLister, error) {
	return resolveForScope(m, scope, m.providers.stackEvents, stackEventsListerFromRuntime, m.stackEventsListerActive)
}
