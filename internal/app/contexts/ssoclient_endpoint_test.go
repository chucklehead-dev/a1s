package contexts

// Endpoint-override coverage for NewSSOClientFromCreds: with
// AWS_ENDPOINT_URL_SSO_OIDC / AWS_ENDPOINT_URL_SSO set (the SDK mock
// harness's convention), both the OIDC and portal clients must talk to the
// configured endpoint instead of the real AWS SSO portal. The test drives
// the full device-auth trio — RegisterClient, StartDeviceAuthorization,
// CreateToken — through the package's own commands against the in-process
// testworld mock, then lists accounts/roles through the portal client.
// Hermetic and in the default tier: the mock approves device codes
// instantly, so no polling wait occurs.

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ssooidc"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestSSOClientHonorsEndpointEnvVarsEndToEnd(t *testing.T) {
	world := testworld.World{
		Accounts: []testworld.Account{{ID: "111111111111", Name: "MockDev"}},
		Regions:  []string{"us-east-1"},
	}
	server := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	t.Setenv("AWS_ENDPOINT_URL_SSO_OIDC", server.URL)
	t.Setenv("AWS_ENDPOINT_URL_SSO", server.URL)
	t.Setenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "false")

	c := NewSSOClientFromCreds("us-east-1", "https://mock.awsapps.com/start", config.SSOCreds{})

	// RegisterClient.
	reg, ok := RegisterSSOClientCmd(c)().(SSORegistrationRegisteredMsg)
	if !ok || reg.ClientID == "" || reg.ClientSecret == "" {
		t.Fatalf("RegisterClient against the mock endpoint failed: %#v", reg)
	}
	if !strings.HasPrefix(reg.ClientID, "mock-client-") {
		t.Fatalf("clientID = %q, want the mock's material — the call must hit the test server", reg.ClientID)
	}
	c.SetRegistration(reg.ClientID, reg.ClientSecret, reg.RegistrationExpires)

	// StartDeviceAuthorization.
	dev, ok := StartDeviceAuthorizationCmd(c)().(DeviceAuthStartedMsg)
	if !ok || dev.DeviceCode == "" {
		t.Fatalf("StartDeviceAuthorization against the mock endpoint failed: %#v", dev)
	}

	// CreateToken (device_code grant; the mock approves instantly).
	params := DeviceAuthParams{
		Region:       c.Region(),
		ClientID:     dev.ClientID,
		ClientSecret: dev.ClientSecret,
		DeviceCode:   dev.DeviceCode,
		Deadline:     DeviceDeadline(dev.ExpiresIn),
	}
	auth, ok := pollTokenOnce(params, c.oidc).(AuthCompleteMsg)
	if !ok || auth.AccessToken == "" {
		t.Fatalf("CreateToken against the mock endpoint failed: %#v", auth)
	}
	if !strings.HasPrefix(auth.AccessToken, "mock-access-token-") {
		t.Fatalf("accessToken = %q, want the mock's material", auth.AccessToken)
	}
	c.SetToken(auth.AccessToken, auth.RefreshToken, auth.TokenExpires)

	// The portal client honors AWS_ENDPOINT_URL_SSO too: account/role listing
	// returns the mock world's account with its fixed roles (three since the
	// mock added a third so SSO pagination genuinely chains).
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	roles, err := c.AccountLister().ListAccountsAndRoles(ctx, auth.AccessToken)
	if err != nil {
		t.Fatalf("ListAccountsAndRoles against the mock endpoint: %v", err)
	}
	if len(roles) != 3 {
		t.Fatalf("roles = %#v, want the mock account's three roles", roles)
	}
	for _, role := range roles {
		if role.AccountID != "111111111111" {
			t.Errorf("role %v has account %q, want the mock world's account", role.RoleName, role.AccountID)
		}
	}
}

// Behavior-neutral when unset: without the env vars, BaseEndpoint stays nil
// on both clients, so the SDK resolves the real SSO portal endpoints exactly
// as before. Asserted on the constructed options — no network involved.
func TestSSOClientEndpointEnvVarsAreOptional(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL_SSO_OIDC", "")
	t.Setenv("AWS_ENDPOINT_URL_SSO", "")
	t.Setenv("AWS_ENDPOINT_URL", "")

	c := NewSSOClientFromCreds("us-east-1", "https://mock.awsapps.com/start", config.SSOCreds{})

	oidc, ok := c.oidc.(*ssooidc.Client)
	if !ok {
		t.Fatalf("oidc client is %T, want *ssooidc.Client", c.oidc)
	}
	if got := oidc.Options().BaseEndpoint; got != nil {
		t.Errorf("oidc BaseEndpoint = %q, want nil without endpoint env vars", *got)
	}
	if got := c.sso.Options().BaseEndpoint; got != nil {
		t.Errorf("sso BaseEndpoint = %q, want nil without endpoint env vars", *got)
	}
}
