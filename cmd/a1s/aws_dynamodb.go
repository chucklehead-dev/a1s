package main

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// dynamoClient returns the DynamoDB client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) dynamoClient() *dynamodb.Client {
	key := newClientKey(s.creds, s.region)
	if s.dynamo == nil || s.dynamoKey != key {
		opts := dynamodb.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "DYNAMODB")
		s.dynamo = dynamodb.New(opts)
		s.dynamoKey = key
	}
	return s.dynamo
}

// dynamoSDKClient builds the production DynamoDB client for the current scope.
func (s *awsSession) dynamoSDKClient() awsclient.DynamoClient {
	return awsclient.DynamoSDKAdapter{Client: s.dynamoClient()}
}
