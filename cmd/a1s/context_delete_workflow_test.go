package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableDeleteResourceUpdatesGroups(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(0)

	confirmContextDelete(t, &m)

	if _, ok := m.contexts.Index.RegionScopes["east"]; ok {
		t.Fatal("deleted resource context still exists")
	}
	group, ok := m.contexts.Index.GroupScopes["both"]
	if !ok {
		t.Fatal("group should remain after deleting one member")
	}
	if got := group.RegionScopeIDs; len(got) != 1 || got[0] != "west" {
		t.Fatalf("group members = %v, want [west]", got)
	}
}

func TestContextTableDeleteCredentialCascadesToResourcesAndGroups(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Tbl.SetCursor(0)

	confirmContextDelete(t, &m)

	if got := len(m.cfg.Credentials); got != 0 {
		t.Fatalf("credentials = %d, want none", got)
	}
	if got := len(m.cfg.RegionScopes); got != 0 {
		t.Fatalf("resource contexts = %d, want none", got)
	}
	if got := len(m.cfg.GroupScopes); got != 0 {
		t.Fatalf("group contexts = %d, want none", got)
	}
	if m.cfg.ActiveScope.Kind != "" || m.state != screenResourceType {
		t.Fatalf("active target/state = %#v/%v, want cleared resource-type screen", m.cfg.ActiveScope, m.state)
	}
}

func TestContextTableDeleteSSORegistrationCascadesToSSORolesAndCreds(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials,
		testSSORegistrationCredential("corp-sso", "corp"),
		testSSORoleCredential("corp-admin", "corp-admin", "corp-sso"),
	)
	m.cfg.RegionScopes = append(m.cfg.RegionScopes, config.RegionScope{
		ID:           "corp-east",
		Alias:        "corp-east",
		CredentialID: "corp-admin",
		Region:       "us-east-1",
	})
	m.contexts.Creds.SSORegistrations = map[config.CredentialID]config.SSOCreds{
		"corp-sso": {AccessToken: "access", TokenExpires: time.Now().Add(time.Hour)},
	}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Tbl.SetCursor(1)

	confirmContextDelete(t, &m)

	if _, ok := m.contexts.Index.Credentials["corp-sso"]; ok {
		t.Fatal("deleted SSO registration credential still exists")
	}
	if _, ok := m.contexts.Index.Credentials["corp-admin"]; ok {
		t.Fatal("SSO role credential still exists after registration delete")
	}
	if _, ok := m.contexts.Index.RegionScopes["corp-east"]; ok {
		t.Fatal("resource context backed by deleted credential still exists")
	}
	if _, ok := m.contexts.Creds.SSORegistrations["corp-sso"]; ok {
		t.Fatal("sensitive SSO registration creds still exist after registration delete")
	}
	storedCreds, err := m.store.Creds.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := storedCreds.SSORegistrations["corp-sso"]; ok {
		t.Fatal("persisted sensitive SSO registration creds still exist after registration delete")
	}
}

func confirmContextDelete(t *testing.T, m *model) {
	t.Helper()
	if cmd := m.contexts.UpdateTable(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}); cmd != nil {
		t.Fatal("delete prompt should open synchronously")
	}
	if m.contexts.Table.Mode != contexts.TableModeDeletePrompt {
		t.Fatal("delete prompt did not open")
	}
	_ = m.contexts.UpdateTable(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.contexts.Table.Mode == contexts.TableModeDeletePrompt {
		t.Fatal("delete prompt should close after confirm")
	}
}
