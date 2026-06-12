package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/awsclient"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ecssdk "github.com/aws/aws-sdk-go-v2/service/ecs"
	ekssdk "github.com/aws/aws-sdk-go-v2/service/eks"
	kinesissdk "github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	s3sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	smsdk "github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	sfnsdk "github.com/aws/aws-sdk-go-v2/service/sfn"
	snssdk "github.com/aws/aws-sdk-go-v2/service/sns"
	sqssdk "github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// awsSession is the mutable, shared AWS context threaded through the root model.
// It tracks the active scope (account/role/region/type) and exposes
// region-scoped service clients built from the role credentials.
type awsSession struct {
	sso *contexts.SSOClient

	creds       aws.CredentialsProvider // role credentials cache; nil until a role is picked
	accountID   string
	accountName string
	roleName    string
	region      string // resource region
	typeName    string

	// Memoized service clients. Each is built lazily on first use and reused
	// until the inputs it was built from change (creds via setRole, or the
	// region). Rebuilding per page/refresh would discard each client's cred
	// cache + HTTP transport + retryer for no benefit; the accessors below
	// rebuild only when the (creds, region) the client was pinned to no longer
	// matches the session.
	cc        *cloudcontrol.Client
	ccKey     clientKey
	ccPrio    *cloudcontrol.Client // dedicated client for the foreground (priority) detail lane
	ccPrioKey clientKey
	cfn       *cloudformation.Client
	cfnKey    clientKey
	cwl       *cloudwatchlogs.Client
	cwlKey    clientKey
	cw        *cloudwatch.Client
	cwKey     clientKey
	ct        *cloudtrail.Client
	ctKey     clientKey
	ssm       *ssm.Client
	ssmKey    clientKey
	lam       *lambda.Client
	lamKey    clientKey

	// --- Kinesis (slice 4) ---
	kin    *kinesissdk.Client
	kinKey clientKey
	// --- end Kinesis ---
	// --- DynamoDB (service wave: DynamoDB viewer/editor) ---
	dynamo    *dynamodb.Client
	dynamoKey clientKey
	// --- end DynamoDB ---
	// --- SQS (service wave) ---
	sqsSvc *sqssdk.Client
	sqsKey clientKey
	// --- end SQS ---

	// --- S3 (slice 2) ---
	s3    *s3sdk.Client
	s3Key clientKey
	// --- end S3 ---
	// --- Step Functions (service wave extra) ---
	sfn    *sfnsdk.Client
	sfnKey clientKey
	// --- end Step Functions ---
	// --- Secrets Manager (service wave: value viewer) ---
	sm    *smsdk.Client
	smKey clientKey
	// --- end Secrets Manager ---
	// --- SNS (service wave: extras) ---
	snsSvc *snssdk.Client
	snsKey clientKey
	// --- end SNS ---
	// --- ECS (ECS exec extra) ---
	ecsSvc *ecssdk.Client
	ecsKey clientKey
	// --- end ECS ---
	// --- EKS (service wave slice 6: kubeconfig + k9s handoff) ---
	eksSvc *ekssdk.Client
	eksKey clientKey
	// --- end EKS ---
}

// clientKey captures the inputs a memoized client was built from, so an
// accessor can detect when the session has moved on and a rebuild is due. The
// creds provider identity changes whenever setRole installs a fresh
// CredentialsProvider, so comparing the interface value detects a role switch;
// region is compared directly.
// The memoization key and endpoint-override helpers live in
// internal/awsclient; these aliases keep the package-local names.
type clientKey = awsclient.ClientKey

func newClientKey(creds aws.CredentialsProvider, region string) clientKey {
	return awsclient.NewClientKey(creds, region)
}

func newCredentialProviderKey(creds aws.CredentialsProvider) awsclient.CredentialProviderKey {
	return awsclient.NewCredentialProviderKey(creds)
}

// setRole swaps the active account/role and rebuilds the role-credentials
// provider. Subsequent ccClient/cfnClient calls use the new role.
func (s *awsSession) setRole(accountID, accountName, roleName string) {
	s.accountID = accountID
	s.accountName = accountName
	s.roleName = roleName
	s.creds = s.sso.RoleCredentialsProvider(accountID, roleName)
}

// setRegion sets the active resource region.
func (s *awsSession) setRegion(region string) {
	s.region = region
}

// setType sets the active resource type.
func (s *awsSession) setType(typeName string) {
	s.typeName = typeName
}

// ccClient returns the CloudControl client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
//
// RetryModeAdaptive adds client-side backoff + a retry-token bucket on top of
// the standard retryer, so transient CloudControl throttles are absorbed
// reactively. The fetcher's own rate.Limiter handles proactive request pacing.
func (s *awsSession) ccClient() *cloudcontrol.Client {
	key := newClientKey(s.creds, s.region)
	if s.cc == nil || s.ccKey != key {
		opts := cloudcontrol.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDCONTROL")
		s.cc = cloudcontrol.New(opts)
		s.ccKey = key
	}
	return s.cc
}

// ccPrioClient returns a SEPARATE CloudControl client reserved for the
// foreground (priority) detail lane, rebuilt + memoized on (creds, region) like
// ccClient. It is a distinct client instance so its RetryModeAdaptive token
// bucket is independent: a user-opened detail fetched through it is never
// pre-clamped by the adaptive throttle that the background detail prefetch + page
// fetches drive down on the shared ccClient. The role-credentials cache (s.creds)
// is shared, so this adds no extra GetRoleCredentials calls.
func (s *awsSession) ccPrioClient() *cloudcontrol.Client {
	key := newClientKey(s.creds, s.region)
	if s.ccPrio == nil || s.ccPrioKey != key {
		opts := cloudcontrol.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDCONTROL")
		s.ccPrio = cloudcontrol.New(opts)
		s.ccPrioKey = key
	}
	return s.ccPrio
}

// cfnClient returns the CloudFormation client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) cfnClient() *cloudformation.Client {
	key := newClientKey(s.creds, s.region)
	if s.cfn == nil || s.cfnKey != key {
		opts := cloudformation.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDFORMATION")
		s.cfn = cloudformation.New(opts)
		s.cfnKey = key
	}
	return s.cfn
}

// cwlClient returns the CloudWatch Logs client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) cwlClient() *cloudwatchlogs.Client {
	key := newClientKey(s.creds, s.region)
	if s.cwl == nil || s.cwlKey != key {
		opts := cloudwatchlogs.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDWATCH_LOGS")
		s.cwl = cloudwatchlogs.New(opts)
		s.cwlKey = key
	}
	return s.cwl
}

// cwClient returns the CloudWatch (metrics) client for the current (creds,
// region), rebuilding + memoizing it only when those inputs change.
func (s *awsSession) cwClient() *cloudwatch.Client {
	key := newClientKey(s.creds, s.region)
	if s.cw == nil || s.cwKey != key {
		opts := cloudwatch.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDWATCH")
		s.cw = cloudwatch.New(opts)
		s.cwKey = key
	}
	return s.cw
}

// ctClient returns the CloudTrail client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) ctClient() *cloudtrail.Client {
	key := newClientKey(s.creds, s.region)
	if s.ct == nil || s.ctKey != key {
		opts := cloudtrail.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "CLOUDTRAIL")
		s.ct = cloudtrail.New(opts)
		s.ctKey = key
	}
	return s.ct
}

// ssmClient returns the SSM client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) ssmClient() *ssm.Client {
	key := newClientKey(s.creds, s.region)
	if s.ssm == nil || s.ssmKey != key {
		opts := ssm.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "SSM")
		s.ssm = ssm.New(opts)
		s.ssmKey = key
	}
	return s.ssm
}

// lambdaClient returns the Lambda client for the current (creds, region),
// rebuilding + memoizing it only when those inputs change.
func (s *awsSession) lambdaClient() *lambda.Client {
	key := newClientKey(s.creds, s.region)
	if s.lam == nil || s.lamKey != key {
		opts := lambda.Options{
			Region:      s.region,
			Credentials: s.creds,
			RetryMode:   aws.RetryModeAdaptive,
		}
		applyBaseEndpoint(&opts.BaseEndpoint, "LAMBDA")
		s.lam = lambda.New(opts)
		s.lamKey = key
	}
	return s.lam
}

func applyBaseEndpoint(dst **string, service string) {
	awsclient.ApplyBaseEndpoint(dst, service)
}

// detailGetter builds the production (background-lane) detail fetcher backed by
// the shared CloudControl client (region + role scoped).
func (s *awsSession) detailGetter() fetch.DetailGetter {
	return ccDetailGetter{CC: s.ccClient()}
}

// priorityDetailGetter builds the foreground-lane detail fetcher backed by the
// dedicated CloudControl client (see ccPrioClient).
func (s *awsSession) priorityDetailGetter() fetch.DetailGetter {
	return ccDetailGetter{CC: s.ccPrioClient()}
}
