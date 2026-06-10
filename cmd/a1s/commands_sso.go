package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	rtdebug "runtime/debug"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

// SSO effect commands: OIDC client registration, device authorization +
// token polling, and the account/role list + stream loaders.

// ---- device auth -----------------------------------------------------------

// registerSSOClientCmd registers an OIDC client for a registration credential.
func registerSSOClientCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		reg, err := c.oidc.RegisterClient(ctx, &ssooidc.RegisterClientInput{
			ClientName: aws.String("a1s"),
			ClientType: aws.String("public"),
			GrantTypes: []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"},
			Scopes:     []string{"sso:account:access"},
		})
		if err != nil {
			return errMsg{err: fmt.Errorf("register client: %w", err)}
		}
		return ssoRegistrationRegisteredMsg{
			clientID:            aws.ToString(reg.ClientId),
			clientSecret:        aws.ToString(reg.ClientSecret),
			registrationExpires: time.Unix(reg.ClientSecretExpiresAt, 0),
		}
	}
}

// startDeviceAuthorizationCmd starts device authorization using an existing
// OIDC client registration and returns the verification URL + poll parameters.
func startDeviceAuthorizationCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		// Snapshot once: this runs on a command goroutine while the Update
		// goroutine may install fresh registration material.
		reg := c.credsSnapshot()
		if reg.ClientID == "" || reg.ClientSecret == "" {
			return errMsg{err: fmt.Errorf("SSO registration is not registered")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		dev, err := c.oidc.StartDeviceAuthorization(ctx, &ssooidc.StartDeviceAuthorizationInput{
			ClientId:     aws.String(reg.ClientID),
			ClientSecret: aws.String(reg.ClientSecret),
			StartUrl:     aws.String(c.startURL),
		})
		if err != nil {
			return errMsg{err: fmt.Errorf("start device authorization: %w", err)}
		}

		return deviceAuthStartedMsg{
			clientID:                reg.ClientID,
			clientSecret:            reg.ClientSecret,
			deviceCode:              aws.ToString(dev.DeviceCode),
			verificationURIComplete: aws.ToString(dev.VerificationUriComplete),
			interval:                dev.Interval,
			expiresIn:               dev.ExpiresIn,
			registrationExpires:     reg.RegistrationExpires,
		}
	}
}

// registerAndStartDeviceAuthCmd registers an OIDC client and starts a device
// authorization, returning the verification URL + poll parameters.
func registerAndStartDeviceAuthCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		msg := registerSSOClientCmd(c)()
		reg, ok := msg.(ssoRegistrationRegisteredMsg)
		if !ok {
			return msg
		}
		c.setRegistration(reg.clientID, reg.clientSecret, reg.registrationExpires)
		return startDeviceAuthorizationCmd(c)()
	}
}

func authorizeSSOClientCmd(c *ssoClient) tea.Cmd {
	return func() tea.Msg {
		if creds := c.credsSnapshot(); creds.AccessToken != "" || creds.RefreshToken != "" {
			ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
			defer cancel()
			if _, err := c.RetrieveToken(ctx); err == nil {
				// One snapshot supplies all three fields so the message carries
				// a consistent access/refresh/expiry triple even if another
				// rotation lands between the refresh and this read. (RetrieveToken's
				// return value is deliberately unused: it could be older than the
				// snapshot, and pairing it with newer refresh material would
				// revert single-use refresh tokens downstream.)
				creds := c.credsSnapshot()
				return authCompleteMsg{
					accessToken:  creds.AccessToken,
					refreshToken: creds.RefreshToken,
					tokenExpires: creds.TokenExpires,
				}
			}
		}
		return startDeviceAuthorizationCmd(c)()
	}
}

// deviceAuthParams carries the immutable poll state for pollTokenCmd.
type deviceAuthParams struct {
	region       string
	clientID     string
	clientSecret string
	deviceCode   string
	interval     time.Duration
	deadline     time.Time
}

// pollTokenOnce performs one device-code CreateToken attempt and maps the
// outcome to a typed message: authTimeoutMsg once past the deadline or on
// ExpiredToken, authPollMsg while authorization is pending or the server asks us
// to slow down (re-arm), authCompleteMsg with the token material on success, and
// errMsg otherwise. It is split out of pollTokenCmd's tea.Tick wrapper, and takes
// the ssooidcAPI seam rather than building a client inline, so the deadline +
// error-class mapping is unit-testable without a tick or a live OIDC endpoint.
func pollTokenOnce(p deviceAuthParams, oidc ssooidcAPI) tea.Msg {
	if time.Now().After(p.deadline) {
		return authTimeoutMsg{}
	}
	ctx := context.Background()
	out, err := oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     &p.clientID,
		ClientSecret: &p.clientSecret,
		DeviceCode:   &p.deviceCode,
		GrantType:    aws.String("urn:ietf:params:oauth:grant-type:device_code"),
	})
	if err != nil {
		if _, ok := errors.AsType[*ssooidctypes.AuthorizationPendingException](err); ok {
			return authPollMsg{}
		}
		if _, ok := errors.AsType[*ssooidctypes.SlowDownException](err); ok {
			return authPollMsg{}
		}
		if _, ok := errors.AsType[*ssooidctypes.ExpiredTokenException](err); ok {
			return authTimeoutMsg{}
		}
		return errMsg{err: fmt.Errorf("create token: %w", err)}
	}
	return authCompleteMsg{
		accessToken:  aws.ToString(out.AccessToken),
		refreshToken: aws.ToString(out.RefreshToken),
		tokenExpires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}
}

// pollTokenCmd waits `interval`, then performs one pollTokenOnce attempt on the
// given OIDC seam (the SSO client's own oidc in production). It re-arms itself via
// authPollMsg while authorization is pending. The poll is deliberately absent
// from the stale-guard matrix: only the active device-auth owner re-arms
// authPollMsg, so navigating away strands the chain rather than mis-delivering a
// stale result.
func pollTokenCmd(p deviceAuthParams, oidc ssooidcAPI) tea.Cmd {
	return tea.Tick(p.interval, func(_ time.Time) tea.Msg {
		return pollTokenOnce(p, oidc)
	})
}

func loadSsoAccountRolesCmd(id config.CredentialID, fingerprint string, c *ssoClient, lister accountLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
		defer cancel()
		token, err := c.RetrieveToken(ctx)
		if err != nil {
			return ssoAccountRolesLoadErrMsg{ssoRegistrationID: id, fingerprint: fingerprint, err: err}
		}
		roles, err := lister.ListAccountsAndRoles(ctx, token)
		if err != nil {
			return ssoAccountRolesLoadErrMsg{ssoRegistrationID: id, fingerprint: fingerprint, err: err}
		}
		items := accountRoleItems(roles)
		if cache != nil {
			_ = cache.PutAccountRoles(string(id), fingerprint, accountRolesFromItems(items))
		}
		return ssoAccountRolesLoadedMsg{ssoRegistrationID: id, fingerprint: fingerprint, items: items, creds: c.credsSnapshot()}
	}
}

type streamingAccountLister interface {
	ListAccountsAndRolesStream(ctx context.Context, token string, emit func(awsclient.AccountRoleUpdate) bool) ([]awsclient.AccountRole, error)
}

func streamSsoAccountRolesCmd(id config.CredentialID, fingerprint string, c *ssoClient, lister accountLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		events := make(chan ssoAccountRolesStreamEvent, 16)
		go runSsoAccountRolesStream(id, fingerprint, c, lister, cache, events)
		return waitForSsoAccountRolesStream(events)()
	}
}

func waitForSsoAccountRolesStream(events <-chan ssoAccountRolesStreamEvent) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-events
		if !ok {
			return ssoAccountRolesStreamMsg{events: events, event: ssoAccountRolesStreamEvent{done: true}}
		}
		return ssoAccountRolesStreamMsg{events: events, event: event}
	}
}

func runSsoAccountRolesStream(id config.CredentialID, fingerprint string, c *ssoClient, lister accountLister, cache *scopecache.Cache, events chan<- ssoAccountRolesStreamEvent) {
	defer close(events)
	ctx, cancel := context.WithTimeout(context.Background(), awsCallTimeout)
	defer cancel()
	send := func(event ssoAccountRolesStreamEvent) bool {
		select {
		case events <- event:
			return true
		case <-ctx.Done():
			return false
		}
	}
	// This is a raw goroutine outside both Bubble Tea and the fetch pool, so it
	// carries its own recovery (the architecture guide's goroutine invariant):
	// convert a panic into a normal stream error event so the modal surfaces it,
	// instead of crashing the whole TUI in alt-screen. Registered after the
	// close(events) defer so it still runs before the channel closes. Delivery
	// must not ride on send(): if the stream ctx already expired, send drops the
	// event and the bare channel close would synthesize a CLEAN done — a panic
	// silently reported as success. The bounded select keeps a wedged consumer
	// from leaking this goroutine forever instead.
	defer func() {
		if v := recover(); v != nil {
			log.Printf("a1s: sso account-role stream panic id=%s: %v\n%s", id, v, rtdebug.Stack())
			event := ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, err: fmt.Errorf("sso account/role listing panicked: %v", v)}
			select {
			case events <- event:
			case <-time.After(5 * time.Second):
			}
		}
	}()
	token, err := c.RetrieveToken(ctx)
	if err != nil {
		send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, err: err})
		return
	}
	var roles []awsclient.AccountRole
	if streamer, ok := lister.(streamingAccountLister); ok {
		roles, err = streamer.ListAccountsAndRolesStream(ctx, token, func(update awsclient.AccountRoleUpdate) bool {
			items := accountRoleItems(update.Items)
			if len(items) == 0 && update.AccountsDiscovered == 0 && update.AccountsCompleted == 0 {
				return true
			}
			return send(ssoAccountRolesStreamEvent{
				ssoRegistrationID:  id,
				fingerprint:        fingerprint,
				items:              items,
				accountsDiscovered: update.AccountsDiscovered,
				accountsCompleted:  update.AccountsCompleted,
			})
		})
	} else {
		roles, err = lister.ListAccountsAndRoles(ctx, token)
		if err == nil {
			items := accountRoleItems(roles)
			if len(items) > 0 {
				send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, items: items})
			}
		}
	}
	if err != nil {
		send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, err: err})
		return
	}
	items := accountRoleItems(roles)
	if cache != nil {
		_ = cache.PutAccountRoles(string(id), fingerprint, accountRolesFromItems(items))
	}
	send(ssoAccountRolesStreamEvent{ssoRegistrationID: id, fingerprint: fingerprint, creds: c.credsSnapshot(), done: true})
}
