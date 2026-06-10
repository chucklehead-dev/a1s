package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableRenameActiveScopeUpdatesHeaderAndResourceTitle(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	if cmd, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}, "AWS::S3::Bucket", true); !ok {
		t.Fatal("activate east target failed")
	} else if cmd == nil {
		t.Fatal("activate east target should start resource loading")
	}
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(0)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contexts.Table.Forms.Rename.SetValue(contexts.RenameAliasField, "renamed-east")

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if got := m.headerContextValue(); !strings.Contains(got, "renamed-east") {
		t.Fatalf("header context = %q, want renamed scope alias", got)
	}
	if got := m.resourceListTitle(); !strings.Contains(got, "renamed-east") {
		t.Fatalf("resource list title = %q, want renamed scope alias", got)
	}
}

func TestContextTableRenameCredentialAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	if cmd == nil {
		t.Fatal("rename prompt should focus alias input")
	}
	if m.contexts.Table.Mode != contexts.TableModeRenamePrompt || !m.contexts.Table.Forms.Rename.Focused(contexts.RenameAliasField) {
		t.Fatal("context table should enter rename prompt mode")
	}
	m.contexts.Table.Forms.Rename.SetValue(contexts.RenameAliasField, "platform-sdk")
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	cc, ok := m.contexts.Index.Credentials["sdk"]
	if !ok || cc.Alias != "platform-sdk" {
		t.Fatalf("credential alias = %#v ok=%v, want platform-sdk", cc, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.Credentials[0].Alias; got != "platform-sdk" {
		t.Fatalf("stored credential alias = %q, want platform-sdk", got)
	}
}

func TestContextTableRenameSSORegistrationAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Tbl.SetCursor(1)

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contexts.Table.Forms.Rename.SetValue(contexts.RenameAliasField, "corp-login")
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	ctx, ok := m.contexts.Index.Credentials["corp-sso"]
	if !ok || ctx.Alias != "corp-login" {
		t.Fatalf("SSO registration alias = %#v ok=%v, want corp-login", ctx, ok)
	}
}

func TestContextTableRenameResourceAndGroupAliases(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contexts.Table.Forms.Rename.SetValue(contexts.RenameAliasField, "primary-east")
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	ref, ok := m.contexts.Index.ScopeByAlias("primary-east")
	if !ok || ref != (config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) {
		t.Fatalf("resource target alias resolve = %#v ok=%v", ref, ok)
	}

	m.contexts.Table.Tbl.SetCursor(2)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contexts.Table.Forms.Rename.SetValue(contexts.RenameAliasField, "primary-both")
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	ref, ok = m.contexts.Index.ScopeByAlias("primary-both")
	if !ok || ref != (config.ScopeRef{Kind: config.ScopeKindGroup, ID: "both"}) {
		t.Fatalf("group target alias resolve = %#v ok=%v", ref, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	foundResource, foundGroup := false, false
	for _, reservation := range stored.ScopeAliasReservations {
		if reservation.Alias == "primary-east" && reservation.OwnerKind == config.AliasOwnerRegionScope && reservation.OwnerID == "east" {
			foundResource = true
		}
		if reservation.Alias == "primary-both" && reservation.OwnerKind == config.AliasOwnerGroupScope && reservation.OwnerID == "both" {
			foundGroup = true
		}
	}
	if !foundResource || !foundGroup {
		t.Fatalf("stored alias reservations missing renamed owners: %#v", stored.ScopeAliasReservations)
	}
}
