package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableSDKSubmitPersistsCredential(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)
	// 's' opens the profile picker; 'm' falls through to the manual form.
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 's', Text: "s"})
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'm', Text: "m"})
	m.contexts.Table.Forms.SDK.SetValue(contexts.SDKAliasField, "dev-sdk")
	m.contexts.Table.Forms.SDK.SetValue(contexts.SDKProfileField, "dev-profile")

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("SDK credential creation should complete synchronously")
	}
	if m.contexts.Table.Mode == contexts.TableModeSDKPrompt {
		t.Fatal("SDK prompt should close after create")
	}
	if !strings.Contains(m.status, "created SDK credential dev-sdk") {
		t.Fatalf("status = %q, want created SDK credential", m.status)
	}
	cc, ok := m.contexts.Index.Credentials["dev-sdk"]
	if !ok {
		t.Fatalf("created credential context missing from context index")
	}
	if cc.Provider != config.CredentialProviderSDKProfile || cc.SDKProfile == nil || cc.SDKProfile.Profile != "dev-profile" {
		t.Fatalf("created credential context = %#v", cc)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(stored.Credentials); got != 2 {
		t.Fatalf("stored credentials = %d, want 2", got)
	}
	created := stored.Credentials[1]
	if created.ID != "dev-sdk" || created.Alias != "dev-sdk" || created.SDKProfile == nil || created.SDKProfile.Profile != "dev-profile" {
		t.Fatalf("stored credential context = %#v", created)
	}
}

func TestContextTableSDKSubmitRejectsAliasConflict(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 's', Text: "s"})
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'm', Text: "m"})
	m.contexts.Table.Forms.SDK.SetValue(contexts.SDKAliasField, "sdk")

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contexts.Table.Mode != contexts.TableModeSDKPrompt {
		t.Fatal("SDK prompt should stay open after alias conflict")
	}
	if !strings.Contains(m.status, "credential alias already exists") {
		t.Fatalf("status = %q, want alias conflict", m.status)
	}
	if got := len(m.cfg.Credentials); got != 1 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}
