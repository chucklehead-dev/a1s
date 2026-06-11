package main

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	kinesissdk "github.com/aws/aws-sdk-go-v2/service/kinesis"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// kinesisClient returns the Kinesis client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) kinesisClient() *kinesissdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.kin == nil || s.kinKey != key {
		opts := kinesissdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "KINESIS")
		s.kin = kinesissdk.New(opts)
		s.kinKey = key
	}
	return s.kin
}

// kinesisAdapter builds the production Kinesis client adapter for the current scope.
func (s *awsSession) kinesisAdapter() awsclient.KinesisClient {
	return awsclient.KinesisAdapter{K: s.kinesisClient()}
}
