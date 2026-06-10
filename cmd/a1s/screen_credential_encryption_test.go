package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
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
	_ = m.openContextTable(contexts.TableCredentials)
	_ = m.contexts.OpenSSORegistrationModal(&m, "corp-sso")

	cmd := m.contexts.RegisterSSORegistration(&m)
	if cmd == nil {
		t.Fatal("opening passphrase prompt should return focus command")
	}
	if m.overlay != overlayCredentialEncryption {
		t.Fatalf("overlay = %v, want credential encryption", m.overlay)
	}
	if m.store.Creds.HasPassphrase() {
		t.Fatal("passphrase should not be set before submit")
	}
	body := ansi.Strip(m.contexts.EncryptionPromptView(&m))
	if strings.HasPrefix(body, "Encrypt Credentials") {
		t.Fatalf("passphrase prompt should render in a modal frame:\n%s", body)
	}
	if !strings.Contains(body, "client secrets") || !strings.Contains(body, "refresh tokens") {
		t.Fatalf("passphrase prompt missing sensitive-material explanation:\n%s", body)
	}

	m.contexts.Encryption.SetValue(contexts.CredentialEncryptionPassphraseField, "secret")
	m.contexts.Encryption.SetValue(contexts.CredentialEncryptionConfirmField, "different")
	if cmd := m.contexts.SubmitEncryptionPrompt(&m); cmd != nil {
		t.Fatal("mismatched passphrases should not resume the SSO action")
	}
	if m.overlay != overlayCredentialEncryption {
		t.Fatalf("overlay after mismatch = %v, want credential encryption", m.overlay)
	}

	m.contexts.Encryption.SetValue(contexts.CredentialEncryptionPassphraseField, "secret")
	m.contexts.Encryption.SetValue(contexts.CredentialEncryptionConfirmField, "secret")
	cmd = m.contexts.SubmitEncryptionPrompt(&m)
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
