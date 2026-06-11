package main

// Lazy origin-scope S3 client accessor (service-wave slice 2). Mirrors the
// ccClient/cwlClient/... pattern in aws.go: the client is built lazily on first
// use and memoized until (creds, region) change. The svc/s3 cluster never holds
// *awsSession — only the resolved awsclient.S3Client interface the Factory hands
// it, so a bucket browsed in one region is always serviced through that region's
// client (origin-scope discipline).

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// s3Client returns the S3 client for the current (creds, region), rebuilding +
// memoizing it only when those inputs change. UsePathStyle is enabled so the
// AWS_ENDPOINT_URL override (the httptest SDK mock) addresses buckets as
// path-style (host/bucket/key) rather than virtual-host style
// (bucket.host/key) — the mock serves a single endpoint.
func (s *awsSession) s3Client() *s3sdk.Client {
	key := newClientKey(s.creds, s.region)
	if s.s3 == nil || s.s3Key != key {
		opts := s3sdk.Options{
			Region:       s.region,
			Credentials:  s.creds,
			RetryMode:    aws.RetryModeAdaptive,
			UsePathStyle: true,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "S3")
		s.s3 = s3sdk.New(opts)
		s.s3Key = key
	}
	return s.s3
}

// s3ObjectClient builds the production S3 client surface for the current scope:
// the modeled-operation adapter plus a presign client for local GET-URL signing.
func (s *awsSession) s3ObjectClient() awsclient.S3Client {
	c := s.s3Client()
	return awsclient.S3Adapter{Client: c, Presign: s3sdk.NewPresignClient(c)}
}
