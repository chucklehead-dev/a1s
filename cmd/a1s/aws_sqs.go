package main

// SQS client accessor for the awsSession. Follows the origin-scope discipline
// from service-wave-design.md §2.6: the client is keyed by (creds, region) so
// a queue row browsed from one scope is always serviced through that scope's
// region client, never the active browser scope's client.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	sqssdk "github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// sqsClient returns the SQS SDK client for the current (creds, region),
// rebuilding and memoizing it only when those inputs change.
func (s *awsSession) sqsClient() *sqssdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.sqsSvc == nil || s.sqsKey != key {
		opts := sqssdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "SQS")
		s.sqsSvc = sqssdk.New(opts)
		s.sqsKey = key
	}
	return s.sqsSvc
}

// sqsPoller builds the production SQS poller for the current scope.
func (s *awsSession) sqsPoller() awsclient.SQSPoller {
	return awsclient.SQSClient{SQS: s.sqsClient()}
}

// sqsConsumer builds the production SQS consumer for the current scope.
func (s *awsSession) sqsConsumer() awsclient.SQSConsumer {
	return awsclient.SQSClient{SQS: s.sqsClient()}
}

// sqsSender builds the production SQS sender for the current scope.
func (s *awsSession) sqsSender() awsclient.SQSSender {
	return awsclient.SQSClient{SQS: s.sqsClient()}
}

// sqsRedriver builds the production SQS redriver for the current scope.
func (s *awsSession) sqsRedriver() awsclient.SQSRedriver {
	return awsclient.SQSClient{SQS: s.sqsClient()}
}
