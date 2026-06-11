package main

// SNS client accessor for the awsSession. Follows the origin-scope discipline
// from service-wave-design.md §2.6: the client is keyed by (creds, region) so
// a topic row browsed from one scope is always serviced through that scope's
// region client, never the active browser scope's client.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	snssdk "github.com/aws/aws-sdk-go-v2/service/sns"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// snsClient returns the SNS SDK client for the current (creds, region),
// rebuilding and memoizing it only when those inputs change.
func (s *awsSession) snsClient() *snssdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.snsSvc == nil || s.snsKey != key {
		opts := snssdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "SNS")
		s.snsSvc = snssdk.New(opts)
		s.snsKey = key
	}
	return s.snsSvc
}

// snsPublisher builds the production SNS publisher for the current scope.
func (s *awsSession) snsPublisher() awsclient.SNSPublisher {
	return awsclient.SNSClient{SNS: s.snsClient()}
}

// snsTopicAttributer builds the production SNS topic-attribute fetcher for the current scope.
func (s *awsSession) snsTopicAttributer() awsclient.SNSTopicAttributer {
	return awsclient.SNSClient{SNS: s.snsClient()}
}
