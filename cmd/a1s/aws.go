package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudcontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// defaultRegions backs SSO registration creation. The SSO portal itself only
// lives in a handful of regions; this is a pragmatic shortlist.
var defaultRegions = []string{
	"us-east-1", "us-east-2", "us-west-1", "us-west-2",
	"ca-central-1",
	"eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3",
	"ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1",
	"ap-southeast-1", "ap-southeast-2",
	"sa-east-1",
}

// ssooidcAPI is the subset of *ssooidc.Client the SSO flow uses: client
// registration, device-authorization start, and CreateToken (device-code grant
// for the initial poll, refresh_token grant for RetrieveToken). It is a test
// seam — *ssooidc.Client satisfies it directly, so production wiring is
// unchanged — letting the token paths (notably the pointer-receiver refresh in
// RetrieveToken and the device-auth poll) be unit-tested against a fake without a
// live OIDC endpoint. It exposes only the three OIDC calls; nothing here persists
// or logs token material (that stays in the model's updateCreds), keeping the
// seam clear of the SSO/creds security boundary.
type ssooidcAPI interface {
	RegisterClient(context.Context, *ssooidc.RegisterClientInput, ...func(*ssooidc.Options)) (*ssooidc.RegisterClientOutput, error)
	StartDeviceAuthorization(context.Context, *ssooidc.StartDeviceAuthorizationInput, ...func(*ssooidc.Options)) (*ssooidc.StartDeviceAuthorizationOutput, error)
	CreateToken(context.Context, *ssooidc.CreateTokenInput, ...func(*ssooidc.Options)) (*ssooidc.CreateTokenOutput, error)
}

// ssoClient owns the OIDC/SSO clients and the token state for a single SSO
// portal. Token state is held behind pointer-receiver methods so a refresh
// performed during RetrieveToken persists on the shared instance (the
// exploratory code used value receivers and silently dropped refreshed
// tokens).
//
// One instance is shared across the Update goroutine (setToken/setRegistration
// on auth messages), tea.Cmd goroutines, the SSO account-role stream goroutine,
// and the SDK credentials cache (roleCredentialsProvider refreshes from
// whatever goroutine needs role creds) — so the mutable material is guarded
// internally rather than by message ordering.
type ssoClient struct {
	region   string // immutable after construction
	startURL string // immutable after construction

	// mu guards the registration + token material below. Hold it only for
	// field access, never across a network call, so the Update goroutine's
	// reads (credsSnapshot, registration checks) can't stall behind a refresh.
	mu                  sync.Mutex
	clientID            string
	clientSecret        string
	registrationExpires time.Time

	accessToken  string
	refreshToken string
	tokenExpires time.Time

	// refreshMu serializes refreshAccessToken round-trips (single flight):
	// concurrent RetrieveToken callers with an expired token wait for one
	// refresh instead of issuing N CreateToken calls.
	refreshMu sync.Mutex

	oidc ssooidcAPI  // immutable after construction
	sso  *sso.Client // immutable after construction
}

func newSSORegistrationClient(reg config.SSORegistrationCredentialProvider, creds config.SSOCreds) *ssoClient {
	return newSSOClientFromCreds(reg.Region, reg.StartURL, creds)
}

func newSSOClientFromCreds(region, startURL string, creds config.SSOCreds) *ssoClient {
	c := &ssoClient{
		region:              region,
		startURL:            startURL,
		clientID:            creds.ClientID,
		clientSecret:        creds.ClientSecret,
		registrationExpires: creds.RegistrationExpires,
		accessToken:         creds.AccessToken,
		refreshToken:        creds.RefreshToken,
		tokenExpires:        creds.TokenExpires,
		oidc: ssooidc.New(ssooidc.Options{
			Region:      region,
			Credentials: aws.AnonymousCredentials{},
		}),
		sso: sso.New(sso.Options{
			Region:      region,
			Credentials: aws.AnonymousCredentials{},
		}),
	}
	return c
}

// setToken records freshly obtained token material.
func (c *ssoClient) setToken(accessToken, refreshToken string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accessToken = accessToken
	c.refreshToken = refreshToken
	c.tokenExpires = expires
}

// setRegistration records OIDC client registration material.
func (c *ssoClient) setRegistration(clientID, clientSecret string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clientID = clientID
	c.clientSecret = clientSecret
	c.registrationExpires = expires
}

func (c *ssoClient) credsSnapshot() config.SSOCreds {
	if c == nil {
		return config.SSOCreds{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return config.SSOCreds{
		ClientID:            c.clientID,
		ClientSecret:        c.clientSecret,
		RegistrationExpires: c.registrationExpires,
		AccessToken:         c.accessToken,
		RefreshToken:        c.refreshToken,
		TokenExpires:        c.tokenExpires,
	}
}

// validAccessToken returns the current access token when it exists and is not
// within TokenSkew of expiry (a token with unknown expiry counts as expired).
func (c *ssoClient) validAccessToken() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accessToken == "" {
		return "", false
	}
	if c.tokenExpires.IsZero() || time.Now().Add(config.TokenSkew).After(c.tokenExpires) {
		return "", false
	}
	return c.accessToken, true
}

// RetrieveToken returns a valid access token, refreshing it via the
// refresh_token grant when the current one has expired. Pointer receiver so
// refreshed tokens persist. Safe for concurrent use; concurrent callers needing
// a refresh share one CreateToken round-trip (refreshMu + revalidation).
func (c *ssoClient) RetrieveToken(ctx context.Context) (string, error) {
	if token, ok := c.validAccessToken(); ok {
		return token, nil
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	// Another caller may have refreshed while we waited on refreshMu.
	if token, ok := c.validAccessToken(); ok {
		return token, nil
	}
	c.mu.Lock()
	accessToken, refreshToken := c.accessToken, c.refreshToken
	c.mu.Unlock()
	if refreshToken == "" {
		if accessToken == "" {
			return "", fmt.Errorf("no SSO access token; authorization required")
		}
		return "", fmt.Errorf("SSO token expired and no refresh token available")
	}
	if err := c.refreshAccessToken(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.accessToken, nil
}

// refreshAccessToken performs one refresh_token grant. Callers serialize via
// refreshMu (see RetrieveToken); mu is held only around field access, not the
// network call.
func (c *ssoClient) refreshAccessToken(ctx context.Context) error {
	if c.oidc == nil {
		return fmt.Errorf("refresh SSO token: OIDC client is not configured")
	}
	c.mu.Lock()
	in := &ssooidc.CreateTokenInput{
		ClientId:     aws.String(c.clientID),
		ClientSecret: aws.String(c.clientSecret),
		GrantType:    aws.String("refresh_token"),
		RefreshToken: aws.String(c.refreshToken),
	}
	c.mu.Unlock()
	out, err := c.oidc.CreateToken(ctx, in)
	if err != nil {
		return fmt.Errorf("refresh SSO token: %w", err)
	}
	if out == nil || out.AccessToken == nil || aws.ToString(out.AccessToken) == "" {
		return fmt.Errorf("refresh SSO token: empty access token")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accessToken = aws.ToString(out.AccessToken)
	if out.RefreshToken != nil {
		c.refreshToken = aws.ToString(out.RefreshToken)
	}
	c.tokenExpires = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	return nil
}

// roleCredentialsProvider returns a cached credentials provider that exchanges
// the SSO token for STS-style role credentials via sso:GetRoleCredentials.
func (c *ssoClient) roleCredentialsProvider(accountID, roleName string) aws.CredentialsProvider {
	refresh := func(ctx context.Context) (aws.Credentials, error) {
		token, err := c.RetrieveToken(ctx)
		if err != nil {
			return aws.Credentials{}, err
		}
		out, err := c.sso.GetRoleCredentials(ctx, &sso.GetRoleCredentialsInput{
			AccessToken: &token,
			AccountId:   &accountID,
			RoleName:    &roleName,
		})
		if err != nil {
			return aws.Credentials{}, fmt.Errorf("get role credentials: %w", err)
		}
		rc := out.RoleCredentials
		return aws.Credentials{
			AccessKeyID:     aws.ToString(rc.AccessKeyId),
			SecretAccessKey: aws.ToString(rc.SecretAccessKey),
			SessionToken:    aws.ToString(rc.SessionToken),
			AccountID:       accountID,
			Expires:         time.UnixMilli(rc.Expiration),
			CanExpire:       true,
		}, nil
	}
	return aws.NewCredentialsCache(aws.CredentialsProviderFunc(refresh))
}

// awsSession is the mutable, shared AWS context threaded through the root model.
// It tracks the active scope (account/role/region/type) and exposes
// region-scoped service clients built from the role credentials.
type awsSession struct {
	sso *ssoClient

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
}

// clientKey captures the inputs a memoized client was built from, so an
// accessor can detect when the session has moved on and a rebuild is due. The
// creds provider identity changes whenever setRole installs a fresh
// CredentialsProvider, so comparing the interface value detects a role switch;
// region is compared directly.
type clientKey struct {
	creds  credentialProviderKey
	region string
}

type credentialProviderKey struct {
	typ  reflect.Type
	ptr  uintptr
	repr string
}

func newClientKey(creds aws.CredentialsProvider, region string) clientKey {
	return clientKey{creds: newCredentialProviderKey(creds), region: region}
}

func newCredentialProviderKey(creds aws.CredentialsProvider) credentialProviderKey {
	if creds == nil {
		return credentialProviderKey{}
	}
	v := reflect.ValueOf(creds)
	t := v.Type()
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice, reflect.UnsafePointer:
		return credentialProviderKey{typ: t, ptr: v.Pointer()}
	default:
		return credentialProviderKey{typ: t, repr: fmt.Sprintf("%#v", creds)}
	}
}

// setRole swaps the active account/role and rebuilds the role-credentials
// provider. Subsequent ccClient/cfnClient calls use the new role.
func (s *awsSession) setRole(accountID, accountName, roleName string) {
	s.accountID = accountID
	s.accountName = accountName
	s.roleName = roleName
	s.creds = s.sso.roleCredentialsProvider(accountID, roleName)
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

func applyBaseEndpoint(dst **string, service string) {
	if strings.EqualFold(os.Getenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS"), "true") {
		return
	}
	for _, key := range []string{"AWS_ENDPOINT_URL_" + service, "AWS_ENDPOINT_URL"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			*dst = aws.String(value)
			return
		}
	}
}

// detailGetter builds the production (background-lane) detail fetcher backed by
// the shared CloudControl client (region + role scoped).
func (s *awsSession) detailGetter() fetch.DetailGetter {
	return ccDetailGetter{cc: s.ccClient()}
}

// priorityDetailGetter builds the foreground-lane detail fetcher backed by the
// dedicated CloudControl client (see ccPrioClient).
func (s *awsSession) priorityDetailGetter() fetch.DetailGetter {
	return ccDetailGetter{cc: s.ccPrioClient()}
}
