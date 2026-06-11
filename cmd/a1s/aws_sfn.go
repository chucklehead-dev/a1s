package main

// Step Functions lazy client accessor. Follows the per-service convention in
// docs/recommendations/service-client-convention.md: one file per service,
// never shared. The matching struct fields are in the delimited block at the
// end of awsSession in cmd/a1s/aws.go.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	sfnsdk "github.com/aws/aws-sdk-go-v2/service/sfn"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// sfnClient returns the Step Functions client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) sfnClient() *sfnsdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.sfn == nil || s.sfnKey != key {
		opts := sfnsdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "SFN")
		s.sfn = sfnsdk.New(opts)
		s.sfnKey = key
	}
	return s.sfn
}

// sfnAdapter builds the production SFN client adapter for the current scope.
func (s *awsSession) sfnAdapter() awsclient.SFNClient {
	return awsclient.SFNAdapter{S: s.sfnClient()}
}
