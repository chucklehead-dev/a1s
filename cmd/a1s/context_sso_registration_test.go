package main

import (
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

	_ = m.openContextTable(contextTableCredentials)

	got := m.contextTable.view(&m)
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
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	m.contextTable.forms.sso.SetValue(contextSSOAliasField, "corp-sso")
	m.contextTable.forms.sso.SetValue(contextSSOStartURLField, "https://corp.awsapps.com/start")
	m.contextTable.forms.sso.SetValue(contextSSORegionField, "us-west-2")

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("SSO registration creation should start registration and authorization")
	}
	if m.state != screenContextTable || m.overlay != overlayNone || m.contextTable.mode != contextTableModeSSORegistrationModal {
		t.Fatalf("state=%v overlay=%v mode=%v, want registration modal", m.state, m.overlay, m.contextTable.mode)
	}
	if !m.spinnerActive {
		t.Fatal("auto authorization should activate the spinner")
	}
	if m.aws == nil || m.aws.accountName != "existing" || m.aws.typeName != "AWS::S3::Bucket" {
		t.Fatalf("browser aws session was clobbered: %#v", m.aws)
	}
	got, ok := credentialContextByID(m.cfg, "corp-sso")
	if !ok || got.Provider != config.CredentialProviderSSORegistration || got.SSORegistration == nil || got.SSORegistration.StartURL != "https://corp.awsapps.com/start" || got.SSORegistration.Region != "us-west-2" {
		t.Fatalf("created credential = %#v, ok=%v", got, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := credentialContextByID(stored, "corp-sso"); !ok || got.Provider != config.CredentialProviderSSORegistration {
		t.Fatalf("stored SSO registration credential = %#v ok=%v", got, ok)
	}
}

func TestContextDeviceAuthStartedPersistsRegistrationUnderSSORegistration(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	reg := testSSORegistrationCredential("corp-sso", "corp-sso")
	m.cfg.Credentials = append(m.cfg.Credentials, reg)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m.state = screenDeviceAuth
	m.deviceAuthSSORegistrationID = "corp-sso"
	m.deviceAuthSso = newSSORegistrationClient(*reg.SSORegistration, config.SSOCreds{})

	m = step(m, deviceAuthStartedMsg{
		clientID:                "client-id",
		clientSecret:            "secret-value",
		deviceCode:              "device-code",
		verificationURIComplete: "https://device.example/verify",
		interval:                1,
		expiresIn:               600,
		registrationExpires:     time.Now().Add(time.Hour),
	})

	got := m.creds.SSORegistrations["corp-sso"]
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
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.openSSORegistrationModal(&m, "corp-sso")
	expires := time.Now().Add(time.Hour)

	m = step(m, deviceAuthStartedMsg{
		clientID:                "client-id",
		clientSecret:            "secret-value",
		deviceCode:              "device-code",
		verificationURIComplete: "https://device.example/verify",
		interval:                1,
		expiresIn:               600,
		registrationExpires:     expires,
	})

	got := m.creds.SSORegistrations["corp-sso"]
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
	if m.contextTable.ssoRegistration == nil || m.contextTable.ssoRegistration.clientID != "client-id" {
		t.Fatalf("modal SSO client was not updated: %#v", m.contextTable.ssoRegistration)
	}
	if !m.contextTable.ssoAuthWaiting || m.contextTable.ssoAuthURI != "https://device.example/verify" {
		t.Fatalf("auth waiting=%v uri=%q", m.contextTable.ssoAuthWaiting, m.contextTable.ssoAuthURI)
	}
	view := m.contextTable.ssoRegistrationModalView(&m)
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
	m.creds = config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"corp-sso": {
			ClientID:            "client-id",
			ClientSecret:        "secret-value",
			RegistrationExpires: time.Now().Add(time.Hour),
		},
	}}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.openSSORegistrationModal(&m, "corp-sso")
	m.contextTable.ssoAuthURI = "https://device.example/verify"
	m.contextTable.ssoAuthWaiting = true
	m.contextTable.ssoAuthParams = deviceAuthParams{
		clientID:     "client-id",
		clientSecret: "secret-value",
		deviceCode:   "device-code",
		interval:     time.Second,
		deadline:     time.Now().Add(time.Minute),
	}
	m.spinnerActive = true
	tokenExpires := time.Now().Add(time.Hour)

	m = step(m, authCompleteMsg{accessToken: "access-token", refreshToken: "refresh-token", tokenExpires: tokenExpires})

	got := m.creds.SSORegistrations["corp-sso"]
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
	if m.contextTable.mode != contextTableModeSSORegistrationModal {
		t.Fatalf("mode = %v, want SSO registration modal", m.contextTable.mode)
	}
	if m.contextTable.ssoAuthWaiting || m.contextTable.ssoAuthURI != "" || m.spinnerActive {
		t.Fatalf("auth prompt still visible: waiting=%v uri=%q spinner=%v", m.contextTable.ssoAuthWaiting, m.contextTable.ssoAuthURI, m.spinnerActive)
	}
	view := m.contextTable.ssoRegistrationModalView(&m)
	if strings.Contains(view, "Authorization URL") || !strings.Contains(view, tokenExpires.Format(time.RFC3339)) {
		t.Fatalf("modal status did not reflect completed authorization:\n%s", view)
	}
}

func TestContextDeviceAuthCompletePersistsTokensAndReturnsToCredentialsTable(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	reg := testSSORegistrationCredential("corp-sso", "corp")
	m.cfg.Credentials = append(m.cfg.Credentials, reg)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m.state = screenDeviceAuth
	m.deviceAuthReturnState = screenResourceList
	m.deviceAuthSSORegistrationID = "corp-sso"
	m.deviceAuthSso = newSSORegistrationClient(*reg.SSORegistration, config.SSOCreds{})

	m = step(m, authCompleteMsg{accessToken: "access-token", refreshToken: "refresh-token", tokenExpires: time.Now().Add(time.Hour)})

	if m.state != screenContextTable || m.overlay != overlayNone || m.contextTable.kind != contextTableCredentials {
		t.Fatalf("state=%v overlay=%v table=%v, want credentials table", m.state, m.overlay, m.contextTable.kind)
	}
	if m.deviceAuthSSORegistrationID != "" || m.deviceAuthSso != nil {
		t.Fatalf("device auth fields not cleared: id=%q client=%v", m.deviceAuthSSORegistrationID, m.deviceAuthSso)
	}
	got := m.creds.SSORegistrations["corp-sso"]
	if got.AccessToken != "access-token" || got.RefreshToken != "refresh-token" {
		t.Fatalf("SSO registration token creds = %#v", got)
	}
	if !strings.Contains(m.status, "authorized SSO registration corp") {
		t.Fatalf("status = %q, want authorized SSO registration", m.status)
	}
}
