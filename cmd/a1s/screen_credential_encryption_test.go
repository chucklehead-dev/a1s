package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestSSORegisterPromptsForCredentialEncryptionPassphrase(t *testing.T) {
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Credentials = []config.Credential{{
		ID:       "corp-sso",
		Alias:    "corp",
		Provider: config.CredentialProviderSSORegistration,
		SSORegistration: &config.SSORegistrationCredentialProvider{
			StartURL: "https://example.awsapps.com/start",
			Region:   "us-east-1",
		},
	}}
	m := newModel(st, cfg, config.Creds{})
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.openSSORegistrationModal(&m, "corp-sso")

	cmd := m.contextTable.registerSSORegistration(&m)
	if cmd == nil {
		t.Fatal("opening passphrase prompt should return focus command")
	}
	if m.overlay != overlayCredentialEncryption {
		t.Fatalf("overlay = %v, want credential encryption", m.overlay)
	}
	if m.store.Creds.HasPassphrase() {
		t.Fatal("passphrase should not be set before submit")
	}
	body := ansi.Strip(m.encryptionPrompt.view(&m))
	if strings.HasPrefix(body, "Encrypt Credentials") {
		t.Fatalf("passphrase prompt should render in a modal frame:\n%s", body)
	}
	if !strings.Contains(body, "client secrets") || !strings.Contains(body, "refresh tokens") {
		t.Fatalf("passphrase prompt missing sensitive-material explanation:\n%s", body)
	}

	m.encryptionPrompt.form.SetValue(credentialEncryptionPassphraseField, "secret")
	m.encryptionPrompt.form.SetValue(credentialEncryptionConfirmField, "different")
	if cmd := m.encryptionPrompt.submit(&m); cmd != nil {
		t.Fatal("mismatched passphrases should not resume the SSO action")
	}
	if m.overlay != overlayCredentialEncryption {
		t.Fatalf("overlay after mismatch = %v, want credential encryption", m.overlay)
	}

	m.encryptionPrompt.form.SetValue(credentialEncryptionPassphraseField, "secret")
	m.encryptionPrompt.form.SetValue(credentialEncryptionConfirmField, "secret")
	cmd = m.encryptionPrompt.submit(&m)
	if cmd == nil {
		t.Fatal("matching passphrase should resume SSO registration")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay after submit = %v, want none", m.overlay)
	}
	if !m.store.Creds.HasPassphrase() {
		t.Fatal("passphrase should be retained in the credential store")
	}
	if !m.spinnerActive {
		t.Fatal("resumed SSO registration should start spinner")
	}
}
