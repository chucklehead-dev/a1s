package main

// Secrets Manager client accessor for the awsSession. Follows the
// origin-scope discipline from service-wave-design.md §2.6: the client is
// keyed by (creds, region) so a secret row browsed from one scope is always
// serviced through that scope's region client, never the active browser
// scope's client.

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	smsdk "github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// secretsManagerClient returns the Secrets Manager SDK client for the current
// (creds, region), rebuilding and memoizing it only when those inputs change.
func (s *awsSession) secretsManagerClient() *smsdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.sm == nil || s.smKey != key {
		opts := smsdk.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "SECRETSMANAGER")
		s.sm = smsdk.New(opts)
		s.smKey = key
	}
	return s.sm
}

// secretsValueFetcher builds the production Secrets Manager value fetcher
// for the current scope.
func (s *awsSession) secretsValueFetcher() awsclient.SecretsValueFetcher {
	return awsclient.SecretsClient{SM: s.secretsManagerClient()}
}
