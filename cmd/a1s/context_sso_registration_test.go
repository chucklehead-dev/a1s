package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableSsoRowsDoNotExposeSecrets(t *testing.T) {
	cfg := activeTargetResourceConfig()
	cfg.Credentials = append(cfg.Credentials, testSSORegistrationCredential("portal", "corp"))
	creds := config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"portal": {ClientID: "client-id", ClientSecret: "secret-value"},
	}}
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, cfg, creds)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})

	_ = m.openContextTable(contexts.TableCredentials)

	got := m.contexts.TableView(&m)
	if !strings.Contains(got, "corp") || !strings.Contains(got, "registered") || !strings.Contains(got, "ssoRegistration") {
		t.Fatalf("credential table missing SSO registration row data:\n%s", got)
	}
	if strings.Contains(got, "secret-value") {
		t.Fatalf("credential table exposed client secret:\n%s", got)
	}
}

func TestContextTableSSOSubmitCreatesRegistrationCredentialAndOpensModal(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.state = screenResourceList
	m.aws = &awsSession{accountName: "existing", typeName: "AWS::S3::Bucket"}
	_ = m.openContextTable(contexts.TableCredentials)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	m.contexts.Table.Forms.SSO.SetValue(contexts.SSOAliasField, "corp-sso")
	m.contexts.Table.Forms.SSO.SetValue(contexts.SSOStartURLField, "https://corp.awsapps.com/start")
	m.contexts.Table.Forms.SSO.SetValue(contexts.SSORegionField, "us-west-2")

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("SSO registration creation should start registration and authorization")
	}
	if m.state != screenContextTable || m.overlay != overlayNone || m.contexts.Table.Mode != contexts.TableModeSSORegistrationModal {
		t.Fatalf("state=%v overlay=%v mode=%v, want registration modal", m.state, m.overlay, m.contexts.Table.Mode)
	}
	if !m.spinnerActive {
		t.Fatal("auto authorization should activate the spinner")
	}
	if m.aws == nil || m.aws.accountName != "existing" || m.aws.typeName != "AWS::S3::Bucket" {
		t.Fatalf("browser aws session was clobbered: %#v", m.aws)
	}
	got, ok := contexts.CredentialContextByID(m.cfg, "corp-sso")
	if !ok || got.Provider != config.CredentialProviderSSORegistration || got.SSORegistration == nil || got.SSORegistration.StartURL != "https://corp.awsapps.com/start" || got.SSORegistration.Region != "us-west-2" {
		t.Fatalf("created credential = %#v, ok=%v", got, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := contexts.CredentialContextByID(stored, "corp-sso"); !ok || got.Provider != config.CredentialProviderSSORegistration {
		t.Fatalf("stored SSO registration credential = %#v ok=%v", got, ok)
	}
}

func TestContextTableSSOModalDeviceAuthStartedPersistsRegistrationAndStatus(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	reg := testSSORegistrationCredential("corp-sso", "corp")
	m.cfg.Credentials = append(m.cfg.Credentials, reg)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contexts.TableCredentials)
	_ = m.contexts.OpenSSORegistrationModal(&m, "corp-sso")
	expires := time.Now().Add(time.Hour)

	m = step(m, contexts.DeviceAuthStartedMsg{
		ClientID:                "client-id",
		ClientSecret:            "secret-value",
		DeviceCode:              "device-code",
		VerificationURIComplete: "https://device.example/verify",
		Interval:                1,
		ExpiresIn:               600,
		RegistrationExpires:     expires,
	})

	got := m.contexts.Creds.SSORegistrations["corp-sso"]
	if got.ClientID != "client-id" || got.ClientSecret != "secret-value" {
		t.Fatalf("SSO registration creds = %#v", got)
	}
	stored, err := m.store.Creds.Load()
	if err != nil {
		t.Fatal(err)
	}
	if stored.SSORegistrations["corp-sso"].ClientSecret != "secret-value" {
		t.Fatalf("stored SSO registration creds = %#v", stored.SSORegistrations["corp-sso"])
	}
	if m.contexts.Table.SSORegistration == nil || m.contexts.Table.SSORegistration.CredsSnapshot().ClientID != "client-id" {
		t.Fatalf("modal SSO client was not updated: %#v", m.contexts.Table.SSORegistration)
	}
	if !m.contexts.Table.SSOAuthWaiting || m.contexts.Table.SSOAuthURI != "https://device.example/verify" {
		t.Fatalf("auth waiting=%v uri=%q", m.contexts.Table.SSOAuthWaiting, m.contexts.Table.SSOAuthURI)
	}
	view := m.contexts.TableView(&m)
	if strings.Contains(view, "unregistered") || !strings.Contains(view, "client-id") || !strings.Contains(view, expires.Format(time.RFC3339)) {
		t.Fatalf("modal status did not reflect persisted registration:\n%s", view)
	}
}

func TestContextTableSSOModalAuthCompletePersistsTokenAndClearsDevicePrompt(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	reg := testSSORegistrationCredential("corp-sso", "corp")
	m.cfg.Credentials = append(m.cfg.Credentials, reg)
	m.contexts.Creds = config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"corp-sso": {
			ClientID:            "client-id",
			ClientSecret:        "secret-value",
			RegistrationExpires: time.Now().Add(time.Hour),
		},
	}}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contexts.TableCredentials)
	_ = m.contexts.OpenSSORegistrationModal(&m, "corp-sso")
	m.contexts.Table.SSOAuthURI = "https://device.example/verify"
	m.contexts.Table.SSOAuthWaiting = true
	m.contexts.Table.SSOAuthParams = contexts.DeviceAuthParams{
		ClientID:     "client-id",
		ClientSecret: "secret-value",
		DeviceCode:   "device-code",
		Interval:     time.Second,
		Deadline:     time.Now().Add(time.Minute),
	}
	m.spinnerActive = true
	tokenExpires := time.Now().Add(time.Hour)

	m = step(m, contexts.AuthCompleteMsg{AccessToken: "access-token", RefreshToken: "refresh-token", TokenExpires: tokenExpires})

	got := m.contexts.Creds.SSORegistrations["corp-sso"]
	if got.AccessToken != "access-token" || got.RefreshToken != "refresh-token" {
		t.Fatalf("SSO registration token creds = %#v", got)
	}
	stored, err := m.store.Creds.Load()
	if err != nil {
		t.Fatal(err)
	}
	if stored.SSORegistrations["corp-sso"].RefreshToken != "refresh-token" {
		t.Fatalf("stored SSO registration token creds = %#v", stored.SSORegistrations["corp-sso"])
	}
	if m.contexts.Table.Mode != contexts.TableModeSSORegistrationModal {
		t.Fatalf("mode = %v, want SSO registration modal", m.contexts.Table.Mode)
	}
	if m.contexts.Table.SSOAuthWaiting || m.contexts.Table.SSOAuthURI != "" || m.spinnerActive {
		t.Fatalf("auth prompt still visible: waiting=%v uri=%q spinner=%v", m.contexts.Table.SSOAuthWaiting, m.contexts.Table.SSOAuthURI, m.spinnerActive)
	}
	view := m.contexts.TableView(&m)
	if strings.Contains(view, "Authorization URL") || !strings.Contains(view, tokenExpires.Format(time.RFC3339)) {
		t.Fatalf("modal status did not reflect completed authorization:\n%s", view)
	}
}

// TestUpdateSweepsRefreshedSSOTokensToStore guards the shell wiring: every
// Update pass persists token material the resolver's cached SSO clients
// refreshed in flight (the lazy refresh_token grant runs on SDK goroutines
// and cannot reach the credential store itself).
// Witness for @guarantee SensitiveMaterialIsolation (specs/a1s.allium): every token-rotating refresh persists through the encrypted store.
func TestUpdateSweepsRefreshedSSOTokensToStore(t *testing.T) {
	cfg := config.Config{Version: config.CurrentConfigVersion, Credentials: []config.Credential{
		testSSORegistrationCredential("portal", "corp"),
		testSSORoleCredential("prod-admin", "prod", "portal"),
	}}
	creds := config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"portal": {
			ClientID:            "client",
			ClientSecret:        "secret",
			RegistrationExpires: time.Now().Add(time.Hour),
			AccessToken:         "access",
			RefreshToken:        "refresh",
			TokenExpires:        time.Now().Add(time.Hour),
		},
	}}
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, cfg, creds)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})

	resolver, ok := m.contexts.Runtime.Resolver().(*contexts.CredentialResolver)
	if !ok {
		t.Fatal("runtime resolver is not a *contexts.CredentialResolver")
	}
	client := resolver.SSOClient("portal", *cfg.Credentials[0].SSORegistration)
	// Simulate the lazy refresh_token grant performed on an SDK goroutine:
	// rotated token material lands on the cached client only.
	client.SetToken("access-2", "refresh-2", time.Now().Add(8*time.Hour))

	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})

	if got := m.contexts.Creds.SSORegistrations["portal"].RefreshToken; got != "refresh-2" {
		t.Fatalf("component creds refresh token after sweep = %q, want refresh-2", got)
	}
	stored, err := st.Creds.Load()
	if err != nil {
		t.Fatalf("Creds.Load: %v", err)
	}
	if got := stored.SSORegistrations["portal"].RefreshToken; got != "refresh-2" {
		t.Fatalf("persisted refresh token = %q, want refresh-2", got)
	}
}
