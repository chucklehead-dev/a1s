package contexts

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

// callTimeout bounds each single AWS call the SSO/scope commands issue.
const callTimeout = 30 * time.Second

// SSO effect commands: OIDC client registration, device authorization +
// token polling, and the account/role list + stream loaders.

// ---- device auth -----------------------------------------------------------

// RegisterSSOClientCmd registers an OIDC client for a registration credential.
func RegisterSSOClientCmd(c *SSOClient) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		reg, err := c.oidc.RegisterClient(ctx, &ssooidc.RegisterClientInput{
			ClientName: aws.String("A1s CLI"),
			ClientType: aws.String("public"),
			GrantTypes: []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"},
			Scopes:     []string{"sso:account:access"},
		})
		if err != nil {
			return ErrMsg{Err: fmt.Errorf("register client: %w", err)}
		}
		return SSORegistrationRegisteredMsg{
			ClientID:            aws.ToString(reg.ClientId),
			ClientSecret:        aws.ToString(reg.ClientSecret),
			RegistrationExpires: time.Unix(reg.ClientSecretExpiresAt, 0),
		}
	}
}

// StartDeviceAuthorizationCmd starts device authorization using an existing
// OIDC client registration and returns the verification URL + poll parameters.
func StartDeviceAuthorizationCmd(c *SSOClient) tea.Cmd {
	return func() tea.Msg {
		// Snapshot once: this runs on a command goroutine while the Update
		// goroutine may install fresh registration material.
		reg := c.CredsSnapshot()
		if reg.ClientID == "" || reg.ClientSecret == "" {
			return ErrMsg{Err: fmt.Errorf("SSO registration is not registered")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		dev, err := c.oidc.StartDeviceAuthorization(ctx, &ssooidc.StartDeviceAuthorizationInput{
			ClientId:     aws.String(reg.ClientID),
			ClientSecret: aws.String(reg.ClientSecret),
			StartUrl:     aws.String(c.startURL),
		})
		if err != nil {
			return ErrMsg{Err: fmt.Errorf("start device authorization: %w", err)}
		}

		return DeviceAuthStartedMsg{
			ClientID:                reg.ClientID,
			ClientSecret:            reg.ClientSecret,
			DeviceCode:              aws.ToString(dev.DeviceCode),
			VerificationURIComplete: aws.ToString(dev.VerificationUriComplete),
			Interval:                dev.Interval,
			ExpiresIn:               dev.ExpiresIn,
			RegistrationExpires:     reg.RegistrationExpires,
		}
	}
}

// RegisterAndStartDeviceAuthCmd registers an OIDC client and starts a device
// authorization, returning the verification URL + poll parameters.
func RegisterAndStartDeviceAuthCmd(c *SSOClient) tea.Cmd {
	return func() tea.Msg {
		msg := RegisterSSOClientCmd(c)()
		reg, ok := msg.(SSORegistrationRegisteredMsg)
		if !ok {
			return msg
		}
		c.SetRegistration(reg.ClientID, reg.ClientSecret, reg.RegistrationExpires)
		return StartDeviceAuthorizationCmd(c)()
	}
}

func AuthorizeSSOClientCmd(c *SSOClient) tea.Cmd {
	return func() tea.Msg {
		if creds := c.CredsSnapshot(); creds.AccessToken != "" || creds.RefreshToken != "" {
			ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
			defer cancel()
			if _, err := c.RetrieveToken(ctx); err == nil {
				// One snapshot supplies all three fields so the message carries
				// a consistent access/refresh/expiry triple even if another
				// rotation lands between the refresh and this read. (RetrieveToken's
				// return value is deliberately unused: it could be older than the
				// snapshot, and pairing it with newer refresh material would
				// revert single-use refresh tokens downstream.)
				creds := c.CredsSnapshot()
				return AuthCompleteMsg{
					AccessToken:  creds.AccessToken,
					RefreshToken: creds.RefreshToken,
					TokenExpires: creds.TokenExpires,
				}
			}
		}
		return StartDeviceAuthorizationCmd(c)()
	}
}

// DeviceAuthParams carries the immutable poll state for PollTokenCmd.
type DeviceAuthParams struct {
	Region       string
	ClientID     string
	ClientSecret string
	DeviceCode   string
	Interval     time.Duration
	Deadline     time.Time
}

// pollTokenOnce performs one device-code CreateToken attempt and maps the
// outcome to a typed message: AuthTimeoutMsg once past the deadline or on
// ExpiredToken, AuthPollMsg while authorization is pending or the server asks us
// to slow down (re-arm), AuthCompleteMsg with the token material on success, and
// errMsg otherwise. It is split out of PollTokenCmd's tea.Tick wrapper, and takes
// the ssooidcAPI seam rather than building a client inline, so the deadline +
// error-class mapping is unit-testable without a tick or a live OIDC endpoint.
func pollTokenOnce(p DeviceAuthParams, oidc ssooidcAPI) tea.Msg {
	if time.Now().After(p.Deadline) {
		return AuthTimeoutMsg{}
	}
	ctx := context.Background()
	out, err := oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     &p.ClientID,
		ClientSecret: &p.ClientSecret,
		DeviceCode:   &p.DeviceCode,
		GrantType:    aws.String("urn:ietf:params:oauth:grant-type:device_code"),
	})
	if err != nil {
		if _, ok := errors.AsType[*ssooidctypes.AuthorizationPendingException](err); ok {
			return AuthPollMsg{}
		}
		if _, ok := errors.AsType[*ssooidctypes.SlowDownException](err); ok {
			return AuthPollMsg{}
		}
		if _, ok := errors.AsType[*ssooidctypes.ExpiredTokenException](err); ok {
			return AuthTimeoutMsg{}
		}
		return ErrMsg{Err: fmt.Errorf("create token: %w", err)}
	}
	return AuthCompleteMsg{
		AccessToken:  aws.ToString(out.AccessToken),
		RefreshToken: aws.ToString(out.RefreshToken),
		TokenExpires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}
}

// PollTokenCmd waits `interval`, then performs one pollTokenOnce attempt on the
// given OIDC seam (the SSO client's own oidc in production). It re-arms itself via
// AuthPollMsg while authorization is pending. The poll is deliberately absent
// from the stale-guard matrix: only the active device-auth owner re-arms
// AuthPollMsg, so navigating away strands the chain rather than mis-delivering a
// stale result.
// PollTokenCmd waits Interval then performs one poll attempt against the
// client's OIDC seam (keeping it unexported in-package).
func PollTokenCmd(p DeviceAuthParams, c *SSOClient) tea.Cmd {
	return pollTokenCmdOn(p, c.oidc)
}

func pollTokenCmdOn(p DeviceAuthParams, oidc ssooidcAPI) tea.Cmd {
	return tea.Tick(p.Interval, func(_ time.Time) tea.Msg {
		return pollTokenOnce(p, oidc)
	})
}

func LoadSsoAccountRolesCmd(id config.CredentialID, fingerprint string, c *SSOClient, lister awsclient.AccountLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		token, err := c.RetrieveToken(ctx)
		if err != nil {
			return SSOAccountRolesLoadErrMsg{SSORegistrationID: id, Fingerprint: fingerprint, Err: err}
		}
		roles, err := lister.ListAccountsAndRoles(ctx, token)
		if err != nil {
			return SSOAccountRolesLoadErrMsg{SSORegistrationID: id, Fingerprint: fingerprint, Err: err}
		}
		items := AccountRoleItems(roles)
		if cache != nil {
			_ = cache.PutAccountRoles(string(id), fingerprint, AccountRolesFromItems(items))
		}
		return SSOAccountRolesLoadedMsg{SSORegistrationID: id, Fingerprint: fingerprint, Items: items, Creds: c.CredsSnapshot()}
	}
}

type streamingAccountLister interface {
	ListAccountsAndRolesStream(ctx context.Context, token string, emit func(awsclient.AccountRoleUpdate) bool) ([]awsclient.AccountRole, error)
}

func StreamSsoAccountRolesCmd(id config.CredentialID, fingerprint string, c *SSOClient, lister awsclient.AccountLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		events := make(chan SSOAccountRolesStreamEvent, 16)
		go runSsoAccountRolesStream(id, fingerprint, c, lister, cache, events)
		return WaitForSsoAccountRolesStream(events)()
	}
}

func WaitForSsoAccountRolesStream(events <-chan SSOAccountRolesStreamEvent) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-events
		if !ok {
			return SSOAccountRolesStreamMsg{Events: events, Event: SSOAccountRolesStreamEvent{Done: true}}
		}
		return SSOAccountRolesStreamMsg{Events: events, Event: event}
	}
}

func runSsoAccountRolesStream(id config.CredentialID, fingerprint string, c *SSOClient, lister awsclient.AccountLister, cache *scopecache.Cache, events chan<- SSOAccountRolesStreamEvent) {
	defer close(events)
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	send := func(event SSOAccountRolesStreamEvent) bool {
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
			event := SSOAccountRolesStreamEvent{SSORegistrationID: id, Fingerprint: fingerprint, Err: fmt.Errorf("sso account/role listing panicked: %v", v)}
			select {
			case events <- event:
			case <-time.After(5 * time.Second):
			}
		}
	}()
	token, err := c.RetrieveToken(ctx)
	if err != nil {
		send(SSOAccountRolesStreamEvent{SSORegistrationID: id, Fingerprint: fingerprint, Err: err})
		return
	}
	var roles []awsclient.AccountRole
	if streamer, ok := lister.(streamingAccountLister); ok {
		roles, err = streamer.ListAccountsAndRolesStream(ctx, token, func(update awsclient.AccountRoleUpdate) bool {
			items := AccountRoleItems(update.Items)
			if len(items) == 0 && update.AccountsDiscovered == 0 && update.AccountsCompleted == 0 {
				return true
			}
			return send(SSOAccountRolesStreamEvent{
				SSORegistrationID:  id,
				Fingerprint:        fingerprint,
				Items:              items,
				AccountsDiscovered: update.AccountsDiscovered,
				AccountsCompleted:  update.AccountsCompleted,
			})
		})
	} else {
		roles, err = lister.ListAccountsAndRoles(ctx, token)
		if err == nil {
			items := AccountRoleItems(roles)
			if len(items) > 0 {
				send(SSOAccountRolesStreamEvent{SSORegistrationID: id, Fingerprint: fingerprint, Items: items})
			}
		}
	}
	if err != nil {
		send(SSOAccountRolesStreamEvent{SSORegistrationID: id, Fingerprint: fingerprint, Err: err})
		return
	}
	items := AccountRoleItems(roles)
	if cache != nil {
		_ = cache.PutAccountRoles(string(id), fingerprint, AccountRolesFromItems(items))
	}
	send(SSOAccountRolesStreamEvent{SSORegistrationID: id, Fingerprint: fingerprint, Creds: c.CredsSnapshot(), Done: true})
}

// LoadSDKProfilesCmd runs shared-config profile discovery off the update loop
// (file I/O) and delivers the result with the picker's generation stamp.
// discover is the Component's seam (tests inject fixtures; production scans
// the env-resolved shared config/credentials files).
func LoadSDKProfilesCmd(gen int, discover func(context.Context) []SDKProfileItem) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		if discover == nil {
			return SDKProfilesLoadedMsg{Gen: gen}
		}
		return SDKProfilesLoadedMsg{Gen: gen, Items: discover(ctx)}
	}
}

func LoadCredentialRegionsCmd(id config.CredentialID, fingerprint string, resolver Resolver, listerFor func(CredentialResolution) awsclient.RegionLister, cache *scopecache.Cache) tea.Cmd {
	return func() tea.Msg {
		if resolver == nil {
			return CredentialRegionsLoadErrMsg{CredentialContextID: id, Fingerprint: fingerprint, Err: fmt.Errorf("credential resolver is not configured")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		resolved, err := resolver.ResolveCredential(ctx, id)
		if err != nil {
			return CredentialRegionsLoadErrMsg{CredentialContextID: id, Fingerprint: fingerprint, Err: err}
		}
		if resolved.Provider == nil {
			return CredentialRegionsLoadErrMsg{CredentialContextID: id, Fingerprint: fingerprint, Err: fmt.Errorf("credential %q resolved no provider", id)}
		}
		if listerFor == nil {
			return CredentialRegionsLoadErrMsg{CredentialContextID: id, Fingerprint: fingerprint, Err: fmt.Errorf("region lister is not configured")}
		}
		lister := listerFor(resolved)
		if lister == nil {
			return CredentialRegionsLoadErrMsg{CredentialContextID: id, Fingerprint: fingerprint, Err: fmt.Errorf("region lister is not configured")}
		}
		regions, err := lister.ListRegions(ctx)
		if err != nil {
			return CredentialRegionsLoadErrMsg{CredentialContextID: id, Fingerprint: fingerprint, Err: err}
		}
		items := RegionItems(regions)
		_ = cache.PutCredentialRegions(string(id), fingerprint, RegionsFromItems(items))
		return CredentialRegionsLoadedMsg{CredentialContextID: id, Fingerprint: fingerprint, Items: items}
	}
}

// DeviceDeadline computes when a device authorization expires.
func DeviceDeadline(expiresIn int32) time.Time {
	return time.Now().Add(time.Duration(expiresIn) * time.Second)
}
