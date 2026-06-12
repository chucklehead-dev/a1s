package main

// CloudWatch alarms client wiring (stream sources wave): the lazy session
// accessors and per-scope/per-runtime resolvers behind the :alarms pane and
// the ALARM-count badge. Group scopes fan out per member region, like the
// scope change watch.
//
// The CloudWatch client is the SAME memoized client the metrics pane uses:
// the session side reuses s.cwClient(); the runtime side recovers the
// runtime's memoized client through its MetricsGetter adapter (a concrete
// awsclient.CWMetricsGetter), falling back to a runtime-equivalent
// construction only if that adapter shape ever changes.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// alarmHistoryLister builds the production alarm-history lister for the
// session's current (creds, region).
func (s *awsSession) alarmHistoryLister() alarmHistoryLister {
	return awsclient.CWAlarmsClient{CW: s.cwClient()}
}

// alarmCounterClient builds the production ALARM-count client for the
// session's current (creds, region).
func (s *awsSession) alarmCounterClient() alarmCounterAPI {
	return awsclient.CWAlarmsClient{CW: s.cwClient()}
}

// alarmHistoryListerFromRuntime adapts one member region runtime.
func alarmHistoryListerFromRuntime(rt *contexts.RegionRuntime) alarmHistoryLister {
	return awsclient.CWAlarmsClient{CW: cwClientFromRuntime(rt)}
}

// cwClientFromRuntime recovers the runtime's memoized CloudWatch client
// through the concrete MetricsGetter adapter; the defensive arm mirrors the
// runtime's own client construction (adaptive retries + the endpoint
// override seam) so behavior is identical either way.
func cwClientFromRuntime(rt *contexts.RegionRuntime) *cloudwatch.Client {
	if g, ok := rt.MetricsGetter().(awsclient.CWMetricsGetter); ok {
		return g.CW
	}
	opts := cloudwatch.Options{
		Region:      rt.Region(),
		Credentials: rt.Credentials(),
		RetryMode:   aws.RetryModeAdaptive,
	}
	awsclient.ApplyBaseEndpoint(&opts.BaseEndpoint, "CLOUDWATCH")
	return cloudwatch.New(opts)
}

// alarmCounterForRuntime resolves the badge's ALARM-count client for one
// member region runtime (the providers seam substitutes a fake in tests).
func (m *model) alarmCounterForRuntime(rt *contexts.RegionRuntime) streams.AlarmCounter {
	if m.providers.alarmCounter != nil {
		return m.providers.alarmCounter(m.aws)
	}
	return awsclient.CWAlarmsClient{CW: cwClientFromRuntime(rt)}
}

// alarmHistoryListerForRuntime resolves the :alarms pane's history lister
// for one member region runtime (providers seam first).
func (m *model) alarmHistoryListerForRuntime(rt *contexts.RegionRuntime) alarmHistoryLister {
	if m.providers.alarmHistory != nil {
		return m.providers.alarmHistory(m.aws)
	}
	return alarmHistoryListerFromRuntime(rt)
}
