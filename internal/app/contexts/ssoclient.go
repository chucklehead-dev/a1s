// Package contexts owns credential/scope/SSO management: the SSO OIDC
// client and token state, credential resolution, the per-scope client
// runtime, and (as the carve proceeds) the context table UI. Token material
// never leaves this package: nothing exported returns raw registration or
// token fields beyond the config.SSOCreds snapshot the persistence path
// requires.
package contexts

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// Region is the SSO portal region the client was built for.
func (c *SSOClient) Region() string { return c.region }

// AccountLister is the production account/role lister over this client's SSO
// API client (keeps the sso client itself unexported).
func (c *SSOClient) AccountLister() awsclient.AccountLister {
	return awsclient.SSOAccountLister{SSO: c.sso}
}

// DefaultRegions backs SSO registration creation. The SSO portal itself only
// lives in a handful of regions; this is a pragmatic shortlist.
var DefaultRegions = []string{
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

// SSOClient owns the OIDC/SSO clients and the token state for a single SSO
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
type SSOClient struct {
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

func NewSSORegistrationClient(reg config.SSORegistrationCredentialProvider, creds config.SSOCreds) *SSOClient {
	return NewSSOClientFromCreds(reg.Region, reg.StartURL, creds)
}

func NewSSOClientFromCreds(region, startURL string, creds config.SSOCreds) *SSOClient {
	// Honor the AWS_ENDPOINT_URL_SSO_OIDC / AWS_ENDPOINT_URL_SSO override
	// convention (the SDK mock harness drives both clients through it);
	// BaseEndpoint stays nil and the SDK resolves the real portal endpoints
	// when the env vars are unset.
	oidcOpts := ssooidc.Options{
		Region:      region,
		Credentials: aws.AnonymousCredentials{},
	}
	awsclient.ApplyBaseEndpoint(&oidcOpts.BaseEndpoint, "SSO_OIDC")
	ssoOpts := sso.Options{
		Region:      region,
		Credentials: aws.AnonymousCredentials{},
	}
	awsclient.ApplyBaseEndpoint(&ssoOpts.BaseEndpoint, "SSO")
	c := &SSOClient{
		region:              region,
		startURL:            startURL,
		clientID:            creds.ClientID,
		clientSecret:        creds.ClientSecret,
		registrationExpires: creds.RegistrationExpires,
		accessToken:         creds.AccessToken,
		refreshToken:        creds.RefreshToken,
		tokenExpires:        creds.TokenExpires,
		oidc:                ssooidc.New(oidcOpts),
		sso:                 sso.New(ssoOpts),
	}
	return c
}

// setToken records freshly obtained token material.
func (c *SSOClient) SetToken(accessToken, refreshToken string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accessToken = accessToken
	c.refreshToken = refreshToken
	c.tokenExpires = expires
}

// setRegistration records OIDC client registration material.
func (c *SSOClient) SetRegistration(clientID, clientSecret string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clientID = clientID
	c.clientSecret = clientSecret
	c.registrationExpires = expires
}

func (c *SSOClient) CredsSnapshot() config.SSOCreds {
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
func (c *SSOClient) validAccessToken() (string, bool) {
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
func (c *SSOClient) RetrieveToken(ctx context.Context) (string, error) {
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
func (c *SSOClient) refreshAccessToken(ctx context.Context) error {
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
func (c *SSOClient) RoleCredentialsProvider(accountID, roleName string) aws.CredentialsProvider {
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

// ClientRegistrationValidAt reports whether the OIDC client registration
// material exists and is unexpired at the given instant.
func (c *SSOClient) ClientRegistrationValidAt(now time.Time) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.clientID != "" &&
		c.clientSecret != "" &&
		!c.registrationExpires.IsZero() &&
		now.Before(c.registrationExpires)
}
