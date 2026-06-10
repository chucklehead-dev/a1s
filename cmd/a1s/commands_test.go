package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"
)

// fakeOIDC is a test double for ssooidcAPI. CreateToken drives the device-auth
// poll and the RetrieveToken refresh path; registerClient/startDeviceAuth drive
// the device-auth *start* path (registerAndStartDeviceAuthCmd). The two start
// hooks are optional — when nil they return (nil, nil), so the poll/refresh tests
// that don't set them are unaffected. It records the CreateToken call count + last
// input so tests can assert the grant type and the pointer-receiver "don't refresh
// twice" property.
type fakeOIDC struct {
	createCalls int
	lastInput   *ssooidc.CreateTokenInput
	createToken func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error)

	registerClient  func(*ssooidc.RegisterClientInput) (*ssooidc.RegisterClientOutput, error)
	startDeviceAuth func(*ssooidc.StartDeviceAuthorizationInput) (*ssooidc.StartDeviceAuthorizationOutput, error)
}

func (f *fakeOIDC) RegisterClient(_ context.Context, in *ssooidc.RegisterClientInput, _ ...func(*ssooidc.Options)) (*ssooidc.RegisterClientOutput, error) {
	if f.registerClient != nil {
		return f.registerClient(in)
	}
	return nil, nil
}

func (f *fakeOIDC) StartDeviceAuthorization(_ context.Context, in *ssooidc.StartDeviceAuthorizationInput, _ ...func(*ssooidc.Options)) (*ssooidc.StartDeviceAuthorizationOutput, error) {
	if f.startDeviceAuth != nil {
		return f.startDeviceAuth(in)
	}
	return nil, nil
}

func (f *fakeOIDC) CreateToken(_ context.Context, in *ssooidc.CreateTokenInput, _ ...func(*ssooidc.Options)) (*ssooidc.CreateTokenOutput, error) {
	f.createCalls++
	f.lastInput = in
	return f.createToken(in)
}

// pollParams builds device-auth poll params with a far-future deadline (so the
// deadline branch is not taken) for the CreateToken-classification tests.
func pollParams() deviceAuthParams {
	return deviceAuthParams{
		region:       "us-east-1",
		clientID:     "cid",
		clientSecret: "csecret",
		deviceCode:   "dev-code",
		interval:     time.Millisecond,
		deadline:     time.Now().Add(time.Hour),
	}
}

// --- pollTokenOnce mapping --------------------------------------------------

func TestPollTokenOnce_DeadlinePassed(t *testing.T) {
	p := pollParams()
	p.deadline = time.Now().Add(-time.Minute) // already expired
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		t.Fatal("CreateToken must not be called once the deadline has passed")
		return nil, nil
	}}
	if _, ok := pollTokenOnce(p, oidc).(authTimeoutMsg); !ok {
		t.Fatal("want authTimeoutMsg past the deadline")
	}
	if oidc.createCalls != 0 {
		t.Errorf("CreateToken called %d times past the deadline, want 0", oidc.createCalls)
	}
}

func TestPollTokenOnce_PendingReArms(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return nil, &ssooidctypes.AuthorizationPendingException{}
	}}
	if _, ok := pollTokenOnce(pollParams(), oidc).(authPollMsg); !ok {
		t.Fatal("want authPollMsg while authorization is pending")
	}
	// The device-code grant must carry the params through to CreateToken.
	if got := aws.ToString(oidc.lastInput.GrantType); got != "urn:ietf:params:oauth:grant-type:device_code" {
		t.Errorf("grant type = %q, want device-code grant", got)
	}
	if got := aws.ToString(oidc.lastInput.DeviceCode); got != "dev-code" {
		t.Errorf("device code = %q, want dev-code", got)
	}
}

func TestPollTokenOnce_SlowDownReArms(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return nil, &ssooidctypes.SlowDownException{}
	}}
	if _, ok := pollTokenOnce(pollParams(), oidc).(authPollMsg); !ok {
		t.Fatal("want authPollMsg on SlowDownException (re-arm, don't error)")
	}
}

func TestPollTokenOnce_ExpiredTimesOut(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return nil, &ssooidctypes.ExpiredTokenException{}
	}}
	if _, ok := pollTokenOnce(pollParams(), oidc).(authTimeoutMsg); !ok {
		t.Fatal("want authTimeoutMsg on ExpiredTokenException")
	}
}

func TestPollTokenOnce_GenericError(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return nil, errors.New("network down")
	}}
	if _, ok := pollTokenOnce(pollParams(), oidc).(errMsg); !ok {
		t.Fatal("want errMsg on an unclassified CreateToken error")
	}
}

func TestPollTokenOnce_Success(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return &ssooidc.CreateTokenOutput{
			AccessToken:  aws.String("access-tok"),
			RefreshToken: aws.String("refresh-tok"),
			ExpiresIn:    3600,
		}, nil
	}}
	msg, ok := pollTokenOnce(pollParams(), oidc).(authCompleteMsg)
	if !ok {
		t.Fatal("want authCompleteMsg on success")
	}
	if msg.accessToken != "access-tok" || msg.refreshToken != "refresh-tok" {
		t.Errorf("tokens = %q/%q, want access-tok/refresh-tok", msg.accessToken, msg.refreshToken)
	}
	if !msg.tokenExpires.After(time.Now()) {
		t.Errorf("tokenExpires = %v, want a future time", msg.tokenExpires)
	}
}

// --- RetrieveToken pointer-receiver refresh ---------------------------------

// TestRetrieveToken_RefreshPersistsOnSharedClient guards the pointer-receiver
// token-refresh contract: an expired token is refreshed via
// the refresh_token grant and the NEW token material must persist on the shared
// *ssoClient, so a later call reuses it instead of refreshing again. The dead
// exploratory value-receiver bug dropped the refreshed token; this is its guard.
func TestRetrieveToken_RefreshPersistsOnSharedClient(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(in *ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		if got := aws.ToString(in.GrantType); got != "refresh_token" {
			t.Errorf("grant type = %q, want refresh_token", got)
		}
		if got := aws.ToString(in.RefreshToken); got != "old-refresh" {
			t.Errorf("refresh token sent = %q, want old-refresh", got)
		}
		return &ssooidc.CreateTokenOutput{
			AccessToken:  aws.String("new-access"),
			RefreshToken: aws.String("new-refresh"),
			ExpiresIn:    3600,
		}, nil
	}}
	c := &ssoClient{
		clientID:     "cid",
		clientSecret: "csecret",
		accessToken:  "old-access",
		refreshToken: "old-refresh",
		tokenExpires: time.Now().Add(-time.Minute), // expired -> forces a refresh
		oidc:         oidc,
	}

	tok, err := c.RetrieveToken(context.Background())
	if err != nil {
		t.Fatalf("RetrieveToken: %v", err)
	}
	if tok != "new-access" {
		t.Errorf("returned token = %q, want new-access", tok)
	}
	// The refresh must persist on the shared instance (the whole point).
	if c.accessToken != "new-access" || c.refreshToken != "new-refresh" {
		t.Errorf("refreshed material did not persist: access=%q refresh=%q", c.accessToken, c.refreshToken)
	}
	if !c.tokenExpires.After(time.Now()) {
		t.Errorf("tokenExpires not advanced: %v", c.tokenExpires)
	}

	// A second call with the now-valid token must NOT refresh again.
	if _, err := c.RetrieveToken(context.Background()); err != nil {
		t.Fatalf("second RetrieveToken: %v", err)
	}
	if oidc.createCalls != 1 {
		t.Errorf("CreateToken called %d times, want 1 (no re-refresh while token valid)", oidc.createCalls)
	}
}

// --- RetrieveToken failure branches -----------------------------------------
//
// These map to the spec's SsoSessionExpires rule (specs/a1s.allium): when no
// valid token can be produced — no access token, an expired token with no refresh
// token, or a failed refresh grant — RetrieveToken surfaces an error, which is
// what drives the session to "unauthorized" (re-auth required). The success
// branch is covered by TestRetrieveToken_RefreshPersistsOnSharedClient above.

func TestRetrieveToken_NoAccessTokenErrors(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		t.Fatal("CreateToken must not be called when there is no access token")
		return nil, nil
	}}
	c := &ssoClient{oidc: oidc}
	if _, err := c.RetrieveToken(context.Background()); err == nil {
		t.Fatal("want an error when no access token is present")
	}
}

func TestRetrieveToken_ExpiredNoRefreshTokenErrors(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		t.Fatal("CreateToken must not be called without a refresh token")
		return nil, nil
	}}
	c := &ssoClient{
		accessToken:  "expired-access",
		tokenExpires: time.Now().Add(-time.Minute), // expired -> refresh attempted
		oidc:         oidc,
	}
	if _, err := c.RetrieveToken(context.Background()); err == nil {
		t.Fatal("want an error when the token is expired and there is no refresh token")
	}
	if oidc.createCalls != 0 {
		t.Errorf("CreateToken called %d times, want 0 (no refresh possible)", oidc.createCalls)
	}
}

func TestRetrieveToken_RefreshGrantFailureErrors(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		return nil, errors.New("invalid_grant")
	}}
	c := &ssoClient{
		clientID:     "cid",
		clientSecret: "csecret",
		accessToken:  "expired-access",
		refreshToken: "old-refresh",
		tokenExpires: time.Now().Add(-time.Minute), // expired -> forces a refresh
		oidc:         oidc,
	}
	if _, err := c.RetrieveToken(context.Background()); err == nil {
		t.Fatal("want an error when the refresh-token grant fails")
	}
	if oidc.createCalls != 1 {
		t.Errorf("CreateToken called %d times, want 1 (one refresh attempt)", oidc.createCalls)
	}
}

func TestRetrieveToken_NoAccessWithRefreshTokenRefreshes(t *testing.T) {
	oidc := &fakeOIDC{createToken: func(in *ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
		if got := aws.ToString(in.GrantType); got != "refresh_token" {
			t.Errorf("grant type = %q, want refresh_token", got)
		}
		return &ssooidc.CreateTokenOutput{
			AccessToken:  aws.String("new-access"),
			RefreshToken: aws.String("new-refresh"),
			ExpiresIn:    3600,
		}, nil
	}}
	c := &ssoClient{
		clientID:     "cid",
		clientSecret: "csecret",
		refreshToken: "old-refresh",
		oidc:         oidc,
	}

	tok, err := c.RetrieveToken(context.Background())
	if err != nil {
		t.Fatalf("RetrieveToken: %v", err)
	}
	if tok != "new-access" || c.refreshToken != "new-refresh" {
		t.Fatalf("refreshed token material = %q/%q, want new-access/new-refresh", tok, c.refreshToken)
	}
}

// statelessOIDC is a record-free ssooidcAPI fake for concurrency tests:
// fakeOIDC mutates createCalls/lastInput without a lock, which the race
// detector would flag as a fake artifact rather than a production race.
type statelessOIDC struct{}

func (statelessOIDC) RegisterClient(context.Context, *ssooidc.RegisterClientInput, ...func(*ssooidc.Options)) (*ssooidc.RegisterClientOutput, error) {
	return nil, nil
}

func (statelessOIDC) StartDeviceAuthorization(context.Context, *ssooidc.StartDeviceAuthorizationInput, ...func(*ssooidc.Options)) (*ssooidc.StartDeviceAuthorizationOutput, error) {
	return nil, nil
}

func (statelessOIDC) CreateToken(context.Context, *ssooidc.CreateTokenInput, ...func(*ssooidc.Options)) (*ssooidc.CreateTokenOutput, error) {
	return &ssooidc.CreateTokenOutput{
		AccessToken:  aws.String("fresh-access"),
		RefreshToken: aws.String("fresh-refresh"),
		ExpiresIn:    3600,
	}, nil
}

// TestSSOClientConcurrentAccess drives the shared *ssoClient from the three
// goroutine classes that touch it in production — Update-loop writers
// (setToken/setRegistration), command/stream snapshot readers, and SDK
// credential-cache refreshers (RetrieveToken) — so `go test -race` proves the
// client's internal locking instead of relying on message ordering.
func TestSSOClientConcurrentAccess(t *testing.T) {
	c := &ssoClient{
		clientID:     "cid",
		clientSecret: "csecret",
		refreshToken: "seed-refresh",
		oidc:         statelessOIDC{},
	}
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			if token, err := c.RetrieveToken(ctx); err == nil && token == "" {
				t.Error("RetrieveToken returned empty token without error")
			}
		}()
		go func() {
			defer wg.Done()
			c.setToken("rotated-access", "rotated-refresh", time.Now().Add(time.Hour))
			c.setRegistration("cid2", "csecret2", time.Now().Add(2*time.Hour))
		}()
		go func() {
			defer wg.Done()
			_ = c.credsSnapshot()
			_ = c.clientRegistrationValidAt(time.Now())
		}()
	}
	wg.Wait()
}

func TestAuthorizeSSOClientCmdRefreshesBeforeDeviceFlow(t *testing.T) {
	oidc := &fakeOIDC{
		createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
			return &ssooidc.CreateTokenOutput{
				AccessToken:  aws.String("new-access"),
				RefreshToken: aws.String("new-refresh"),
				ExpiresIn:    3600,
			}, nil
		},
		startDeviceAuth: func(*ssooidc.StartDeviceAuthorizationInput) (*ssooidc.StartDeviceAuthorizationOutput, error) {
			t.Fatal("device authorization should not start when refresh succeeds")
			return nil, nil
		},
	}
	c := &ssoClient{
		clientID:     "cid",
		clientSecret: "csecret",
		accessToken:  "expired-access",
		refreshToken: "old-refresh",
		tokenExpires: time.Now().Add(-time.Minute),
		oidc:         oidc,
	}

	msg, ok := authorizeSSOClientCmd(c)().(authCompleteMsg)
	if !ok {
		t.Fatalf("authorizeSSOClientCmd returned %T, want authCompleteMsg", msg)
	}
	if msg.accessToken != "new-access" || msg.refreshToken != "new-refresh" {
		t.Fatalf("auth tokens = %q/%q, want new-access/new-refresh", msg.accessToken, msg.refreshToken)
	}
}

func TestAuthorizeSSOClientCmdFallsBackToDeviceFlow(t *testing.T) {
	secretExpiry := time.Now().Add(time.Hour).Unix()
	oidc := &fakeOIDC{
		createToken: func(*ssooidc.CreateTokenInput) (*ssooidc.CreateTokenOutput, error) {
			return nil, errors.New("invalid_grant")
		},
		startDeviceAuth: func(*ssooidc.StartDeviceAuthorizationInput) (*ssooidc.StartDeviceAuthorizationOutput, error) {
			return &ssooidc.StartDeviceAuthorizationOutput{
				DeviceCode:              aws.String("device-code"),
				VerificationUriComplete: aws.String("https://device.example/verify"),
				Interval:                1,
				ExpiresIn:               600,
			}, nil
		},
	}
	c := &ssoClient{
		clientID:            "cid",
		clientSecret:        "csecret",
		registrationExpires: time.Unix(secretExpiry, 0),
		accessToken:         "expired-access",
		refreshToken:        "old-refresh",
		tokenExpires:        time.Now().Add(-time.Minute),
		oidc:                oidc,
	}

	msg, ok := authorizeSSOClientCmd(c)().(deviceAuthStartedMsg)
	if !ok {
		t.Fatalf("authorizeSSOClientCmd returned %T, want deviceAuthStartedMsg", msg)
	}
	if msg.verificationURIComplete != "https://device.example/verify" {
		t.Fatalf("verification URL = %q", msg.verificationURIComplete)
	}
	if oidc.createCalls != 1 {
		t.Fatalf("refresh attempts = %d, want 1", oidc.createCalls)
	}
}

// --- registerAndStartDeviceAuthCmd (the ConfigureSso device-auth start) -------
//
// Maps to the spec's ConfigureSso rule, whose ensures creates a
// DeviceAuthorization with a verification URL and a deadline. The command
// registers an OIDC client, starts a device authorization, and folds both results
// into a single deviceAuthStartedMsg.

func TestRegisterAndStartDeviceAuthCmd_Success(t *testing.T) {
	secretExpiry := time.Now().Add(90 * 24 * time.Hour).Unix()
	oidc := &fakeOIDC{
		registerClient: func(*ssooidc.RegisterClientInput) (*ssooidc.RegisterClientOutput, error) {
			return &ssooidc.RegisterClientOutput{
				ClientId:              aws.String("client-id"),
				ClientSecret:          aws.String("client-secret"),
				ClientSecretExpiresAt: secretExpiry,
			}, nil
		},
		startDeviceAuth: func(*ssooidc.StartDeviceAuthorizationInput) (*ssooidc.StartDeviceAuthorizationOutput, error) {
			return &ssooidc.StartDeviceAuthorizationOutput{
				DeviceCode:              aws.String("dev-code"),
				VerificationUriComplete: aws.String("https://device.sso/verify?code=ABCD"),
				Interval:                5,
				ExpiresIn:               600,
			}, nil
		},
	}
	c := &ssoClient{startURL: "https://my-org.awsapps.com/start", oidc: oidc}

	msg, ok := registerAndStartDeviceAuthCmd(c)().(deviceAuthStartedMsg)
	if !ok {
		t.Fatal("want deviceAuthStartedMsg on success")
	}
	if msg.clientID != "client-id" || msg.clientSecret != "client-secret" {
		t.Errorf("registration material = %q/%q, want client-id/client-secret", msg.clientID, msg.clientSecret)
	}
	if msg.deviceCode != "dev-code" || msg.verificationURIComplete != "https://device.sso/verify?code=ABCD" {
		t.Errorf("device-auth material = %q/%q", msg.deviceCode, msg.verificationURIComplete)
	}
	if msg.interval != 5 || msg.expiresIn != 600 {
		t.Errorf("interval/expiresIn = %d/%d, want 5/600", msg.interval, msg.expiresIn)
	}
	if msg.registrationExpires.Unix() != secretExpiry {
		t.Errorf("registrationExpires = %d, want unix %d", msg.registrationExpires.Unix(), secretExpiry)
	}
}

func TestRegisterAndStartDeviceAuthCmd_RegisterError(t *testing.T) {
	oidc := &fakeOIDC{
		registerClient: func(*ssooidc.RegisterClientInput) (*ssooidc.RegisterClientOutput, error) {
			return nil, errors.New("register denied")
		},
		startDeviceAuth: func(*ssooidc.StartDeviceAuthorizationInput) (*ssooidc.StartDeviceAuthorizationOutput, error) {
			t.Fatal("StartDeviceAuthorization must not be called when RegisterClient fails")
			return nil, nil
		},
	}
	c := &ssoClient{startURL: "https://my-org.awsapps.com/start", oidc: oidc}
	if _, ok := registerAndStartDeviceAuthCmd(c)().(errMsg); !ok {
		t.Fatal("want errMsg when RegisterClient fails")
	}
}

func TestRegisterAndStartDeviceAuthCmd_StartError(t *testing.T) {
	oidc := &fakeOIDC{
		registerClient: func(*ssooidc.RegisterClientInput) (*ssooidc.RegisterClientOutput, error) {
			return &ssooidc.RegisterClientOutput{ClientId: aws.String("c"), ClientSecret: aws.String("s")}, nil
		},
		startDeviceAuth: func(*ssooidc.StartDeviceAuthorizationInput) (*ssooidc.StartDeviceAuthorizationOutput, error) {
			return nil, errors.New("start denied")
		},
	}
	c := &ssoClient{startURL: "https://my-org.awsapps.com/start", oidc: oidc}
	if _, ok := registerAndStartDeviceAuthCmd(c)().(errMsg); !ok {
		t.Fatal("want errMsg when StartDeviceAuthorization fails")
	}
}
