package main

import (
	"fmt"
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestContextTableSSORoleCreatesMarkedCredentials(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Tbl.SetCursor(len(m.cfg.Credentials) - 1)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'o', Text: "o"})
	if cmd == nil {
		t.Fatal("opening SSO role creation should start loading account/role rows")
	}
	if m.contexts.Table.Mode != contexts.TableModeA1SSSOAccountRoles || !m.contexts.Table.SSORoleFlow.Load.Active() || m.contexts.Table.SSORoleFlow.SelectedSSO != "corp-sso" {
		t.Fatalf("picker state = mode %v loading %v selected %q", m.contexts.Table.Mode, m.contexts.Table.SSORoleFlow.Load.Active(), m.contexts.Table.SSORoleFlow.SelectedSSO)
	}
	refreshedCreds := config.SSOCreds{
		ClientID:            "client",
		ClientSecret:        "secret",
		RegistrationExpires: time.Now().Add(time.Hour),
		AccessToken:         "new-access",
		RefreshToken:        "new-refresh",
		TokenExpires:        time.Now().Add(time.Hour),
	}
	_ = m.contexts.UpdateTable(&m, contexts.SSOAccountRolesLoadedMsg{
		SSORegistrationID: "corp-sso",
		Fingerprint:       contexts.SSORegistrationFingerprint("corp-sso", *m.cfg.Credentials[1].SSORegistration),
		Creds:             refreshedCreds,
		Items: []contexts.AccountRoleItem{
			{AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access"},
			{AccountID: "210987654321", AccountName: "Shared Services", RoleName: "Read Only"},
		},
	})
	if m.contexts.Table.SSORoleFlow.Load.Active() || m.spinnerActive {
		t.Fatal("loaded account/role rows should clear loading state")
	}
	if len(m.contexts.Table.SSORoleFlow.Rows) != 2 || m.contexts.Table.SSORoleFlow.Rows[0].Exists || m.contexts.Table.SSORoleFlow.Rows[1].Exists {
		t.Fatalf("loaded rows = %#v, want two creatable rows", m.contexts.Table.SSORoleFlow.Rows)
	}
	m.contexts.Table.SSORoleFlow.Tbl.SetMarks(map[string]struct{}{
		m.contexts.Table.SSORoleFlow.Rows[0].Key(): {},
		m.contexts.Table.SSORoleFlow.Rows[1].Key(): {},
	})
	if got := m.contexts.Creds.SSORegistrations["corp-sso"]; got.AccessToken != "new-access" || got.RefreshToken != "new-refresh" {
		t.Fatalf("refreshed SSO creds were not persisted before credential creation: %#v", got)
	}

	cmd = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("SSO role credential creation should complete synchronously")
	}
	if m.contexts.Table.Mode == contexts.TableModeA1SSSOAccountRoles {
		t.Fatal("SSO role picker should close after create")
	}
	cc, ok := m.contexts.Index.Credentials["production-administrator-access"]
	if !ok {
		t.Fatalf("production credential context missing from context index; status=%q rows=%#v marks=%#v contexts=%#v", m.status, m.contexts.Table.SSORoleFlow.Rows, m.contexts.Table.SSORoleFlow.Tbl.Marks(), m.cfg.Credentials)
	}
	if cc.Provider != config.CredentialProviderSSORole || cc.SSORole == nil {
		t.Fatalf("created credential context = %#v", cc)
	}
	if cc.SSORole.RegistrationCredentialID != "corp-sso" || cc.SSORole.AccountID != "123456789012" || cc.SSORole.AccountName != "Production" || cc.SSORole.RoleName != "Administrator Access" {
		t.Fatalf("created SSO role payload = %#v", cc.SSORole)
	}
	if _, ok := m.contexts.Index.Credentials["shared-services-read-only"]; !ok {
		t.Fatal("second marked credential context missing from context index")
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(stored.Credentials); got != 4 {
		t.Fatalf("stored credentials = %d, want sdk plus registration plus two SSO role credentials", got)
	}
}

func TestContextTableSSORoleStreamingRowsUpdateActivity(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Tbl.SetCursor(len(m.cfg.Credentials) - 1)
	if cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'o', Text: "o"}); cmd == nil {
		t.Fatal("opening SSO role creation should start streaming account/role rows")
	}
	if got := m.contexts.TableActivityText(); !strings.Contains(got, "SSO roles: 0 complete, 1 pending") {
		t.Fatalf("loading status = %q, want initial SSO role progress", got)
	}
	fingerprint := contexts.SSORegistrationFingerprint("corp-sso", *m.cfg.Credentials[1].SSORegistration)

	_ = m.handleSsoAccountRolesStream(contexts.SSOAccountRolesStreamMsg{
		Event: contexts.SSOAccountRolesStreamEvent{
			SSORegistrationID: "corp-sso",
			Fingerprint:       fingerprint,
			Items: []contexts.AccountRoleItem{{
				AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access",
			}},
			AccountsDiscovered: 1,
			AccountsCompleted:  1,
		},
	})

	if got := len(m.contexts.Table.SSORoleFlow.Rows); got != 1 {
		t.Fatalf("streamed rows = %d, want 1", got)
	}
	if got := m.contexts.TableActivityText(); !strings.Contains(got, "SSO roles: 0 complete, 1 pending") || !strings.Contains(got, "accounts 1/1") || !strings.Contains(got, "1 rows") {
		t.Fatalf("loading status after chunk = %q, want pending progress with row count", got)
	}

	_ = m.handleSsoAccountRolesStream(contexts.SSOAccountRolesStreamMsg{
		Event: contexts.SSOAccountRolesStreamEvent{
			SSORegistrationID: "corp-sso",
			Fingerprint:       fingerprint,
			Creds:             config.SSOCreds{AccessToken: "fresh"},
			Done:              true,
		},
	})

	if m.contexts.Table.SSORoleFlow.Load.Active() || m.spinnerActive {
		t.Fatal("terminal stream event should clear SSO loading state")
	}
	if got := m.contexts.TableActivityText(); got != "" {
		t.Fatalf("loading status after done = %q, want empty", got)
	}
	if got := m.contexts.Creds.SSORegistrations["corp-sso"].AccessToken; got != "fresh" {
		t.Fatalf("persisted SSO access token = %q, want fresh", got)
	}
}

func TestContextTableSSORoleFirstStreamKeepsCursorVisibleAfterScrolledTable(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	for i := 0; i < 24; i++ {
		alias := fmt.Sprintf("sdk-%02d", i)
		m.cfg.Credentials = append(m.cfg.Credentials, config.Credential{
			ID:       config.CredentialID(alias),
			Alias:    alias,
			Provider: config.CredentialProviderSDKProfile,
			SDKProfile: &config.SDKProfileCredentialProvider{
				Profile: alias,
			},
		})
	}
	m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: 14})
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.SetTableSize(termWidth, 6)
	m.contexts.Table.Tbl.MoveDown(len(m.cfg.Credentials) - 1)

	if cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'o', Text: "o"}); cmd == nil {
		t.Fatal("opening SSO role creation should start loading")
	}
	fingerprint := contexts.SSORegistrationFingerprint("corp-sso", *m.cfg.Credentials[len(m.cfg.Credentials)-1].SSORegistration)
	_ = m.handleSsoAccountRolesStream(contexts.SSOAccountRolesStreamMsg{
		Event: contexts.SSOAccountRolesStreamEvent{
			SSORegistrationID: "corp-sso",
			Fingerprint:       fingerprint,
			Items: []contexts.AccountRoleItem{
				{AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access"},
				{AccountID: "210987654321", AccountName: "Shared Services", RoleName: "Read Only"},
			},
			AccountsDiscovered: 2,
			AccountsCompleted:  2,
		},
	})

	if got := m.contexts.Table.SSORoleFlow.Tbl.Cursor(); got != 0 {
		t.Fatalf("cursor = %d, want first streamed row selected", got)
	}
	if view := m.contexts.Table.SSORoleFlow.Tbl.View(); !strings.Contains(view, "Production") {
		t.Fatalf("selected first streamed row is not visible:\n%s", view)
	}
}

func TestContextTableA1SSOExistingRowsAreNotMarkedOrCreated(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.cfg.Credentials = append(m.cfg.Credentials,
		testSSORegistrationCredential("corp-sso", "corp"),
		testSSORoleCredential("production-administrator-access", "production-administrator-access", "corp-sso"),
	)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contexts.TableCredentials)
	m.contexts.Table.Tbl.SetCursor(1)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'o', Text: "o"})
	_ = m.contexts.UpdateTable(&m, contexts.SSOAccountRolesLoadedMsg{
		SSORegistrationID: "corp-sso",
		Fingerprint:       contexts.SSORegistrationFingerprint("corp-sso", *m.cfg.Credentials[1].SSORegistration),
		Items: []contexts.AccountRoleItem{{
			AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access",
		}},
	})
	_ = m.contexts.UpdateTable(&m, spaceKey())
	if got := m.contexts.Table.SSORoleFlow.Tbl.MarkCount(); got != 0 {
		t.Fatalf("marks = %d, want existing row to be unmarkable", got)
	}

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contexts.Table.Mode != contexts.TableModeA1SSSOAccountRoles {
		t.Fatal("picker should stay open when no creatable row is selected")
	}
	if !strings.Contains(m.status, "mark account/role rows") {
		t.Fatalf("status = %q, want mark account/role rows", m.status)
	}
	if got := len(m.cfg.Credentials); got != 3 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}

func TestContextTableA1SSORoleAliasCanBeRenamedBeforeCreate(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.contexts.Table.Mode = contexts.TableModeA1SSSOAccountRoles
	m.contexts.Table.SSORoleFlow.Rows = []contexts.AccountRoleRow{{
		RegistrationID:    "corp-sso",
		RegistrationAlias: "corp",
		Item:              contexts.AccountRoleItem{AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access"},
		Alias:             "production-administrator-access",
	}}
	m.contexts.Table.SSORoleFlow.RebuildRows(&m.contexts.Table)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})

	if cmd == nil {
		t.Fatal("SSO role alias prompt should focus alias input")
	}
	if m.contexts.Table.Mode != contexts.TableModeA1SSOAliasPrompt || !m.contexts.Table.Forms.Rename.Focused(contexts.RenameAliasField) {
		t.Fatal("SSO role picker should enter alias prompt mode")
	}
	m.contexts.Table.Forms.Rename.SetValue(contexts.RenameAliasField, "prod-admin")
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contexts.Table.Mode != contexts.TableModeA1SSSOAccountRoles {
		t.Fatal("SSO role alias prompt should return to account/role picker")
	}
	if got := m.contexts.Table.SSORoleFlow.Rows[0].Alias; got != "prod-admin" {
		t.Fatalf("pending SSO role alias = %q, want prod-admin", got)
	}
	if rows := m.contexts.Table.SSORoleFlow.Tbl.Rows(); len(rows) != 1 || rows[0][1] != "prod-admin" {
		t.Fatalf("rendered account/role rows = %#v, want renamed alias", rows)
	}
}

func TestContextTableA1SSORefreshMergesCachedRows(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	reg := testSSORegistrationCredential("corp-sso", "corp")
	m.cfg.Credentials = append(m.cfg.Credentials, reg)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	fingerprint := contexts.SSORegistrationFingerprint("corp-sso", *reg.SSORegistration)
	m.contexts.Table.Mode = contexts.TableModeA1SSSOAccountRoles
	m.contexts.Table.SSORoleFlow.Fingerprints = map[config.CredentialID]string{"corp-sso": fingerprint}
	m.contexts.Table.SSORoleFlow.Load.Begin(1)
	m.contexts.Table.SSORoleFlow.AddRows(&m.contexts, &m, "corp-sso", []contexts.AccountRoleItem{{
		AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access",
	}})
	m.contexts.Table.SSORoleFlow.Rows[0].Alias = "renamed-admin"

	_ = m.contexts.UpdateTable(&m, contexts.SSOAccountRolesLoadedMsg{
		SSORegistrationID: "corp-sso",
		Fingerprint:       fingerprint,
		Items: []contexts.AccountRoleItem{
			{AccountID: "123456789012", AccountName: "Production", RoleName: "Administrator Access"},
			{AccountID: "210987654321", AccountName: "Shared Services", RoleName: "Read Only"},
		},
	})

	if len(m.contexts.Table.SSORoleFlow.Rows) != 2 {
		t.Fatalf("account/role rows = %#v, want cached row merged with one new row", m.contexts.Table.SSORoleFlow.Rows)
	}
	adminRows := 0
	for _, row := range m.contexts.Table.SSORoleFlow.Rows {
		if row.RegistrationID == "corp-sso" && row.Item.AccountID == "123456789012" && row.Item.RoleName == "Administrator Access" {
			adminRows++
			if row.Alias != "renamed-admin" {
				t.Fatalf("merged row alias = %q, want pending rename preserved", row.Alias)
			}
		}
	}
	if adminRows != 1 {
		t.Fatalf("admin row count = %d, want one merged row: %#v", adminRows, m.contexts.Table.SSORoleFlow.Rows)
	}
}

func TestContextTableA1SSOMarksFollowAccountRoleKeysAfterMerge(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.contexts.Table.Mode = contexts.TableModeA1SSSOAccountRoles

	m.contexts.Table.SSORoleFlow.AddRows(&m.contexts, &m, "corp-sso", []contexts.AccountRoleItem{{
		AccountID: "200000000000", AccountName: "Beta", RoleName: "Administrator",
	}})
	markedKey := m.contexts.Table.SSORoleFlow.Rows[0].Key()
	m.contexts.Table.SSORoleFlow.Tbl.SetMarks(map[string]struct{}{markedKey: {}})

	m.contexts.Table.SSORoleFlow.AddRows(&m.contexts, &m, "corp-sso", []contexts.AccountRoleItem{
		{AccountID: "100000000000", AccountName: "Alpha", RoleName: "ReadOnly"},
		{AccountID: "200000000000", AccountName: "Beta", RoleName: "Administrator"},
	})

	rows := m.contexts.Table.SSORoleFlow.Tbl.Rows()
	if len(rows) != 2 {
		t.Fatalf("rows = %#v, want two account-role rows", rows)
	}
	if rows[0][3] != "Alpha" || rows[0][0] != "" {
		t.Fatalf("first row = %#v, want unmarked Alpha row", rows[0])
	}
	if rows[1][3] != "Beta" || rows[1][0] != "*" {
		t.Fatalf("second row = %#v, want marked Beta row after resort", rows[1])
	}
}

func TestContextTableSSORoleRequiresSelectedRegistration(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'o', Text: "o"})

	if cmd != nil {
		t.Fatal("SSO role prompt should not open without an SSO registration")
	}
	if !strings.Contains(m.status, "mark or select SSO registration") {
		t.Fatalf("status = %q, want mark or select SSO registration", m.status)
	}
	if m.contexts.Table.Mode == contexts.TableModeA1SSSOAccountRoles {
		t.Fatal("SSO role prompt opened without an SSO registration")
	}
}

func TestContextTableScopeCreationFromRenamedSSORoleDoesNotPanic(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.cfg.Credentials = append(m.cfg.Credentials,
		testSSORegistrationCredential("corp-sso", "corp"),
		testSSORoleCredential("prod-admin", "prod-admin-renamed", "corp-sso"),
	)
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contexts.TableResources)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	_ = m.contexts.TableView(&m)
	credentialRow := -1
	for i, id := range m.contexts.Table.RegionFlow.CredentialIDs {
		if id == "prod-admin" {
			credentialRow = i
			break
		}
	}
	if credentialRow < 0 {
		t.Fatalf("renamed SSO role credential missing from scope credential rows: %v", m.contexts.Table.RegionFlow.CredentialIDs)
	}
	m.contexts.Table.RegionFlow.CredentialTbl.SetCursor(credentialRow)
	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("selecting renamed SSO role credential should start region loading")
	}
	_ = m.contexts.TableView(&m)
	fingerprint := contexts.CredentialContextFingerprint(m.cfg, "prod-admin")
	_ = m.contexts.UpdateTable(&m, contexts.CredentialRegionsLoadedMsg{
		CredentialContextID: "prod-admin",
		Fingerprint:         fingerprint,
		Items:               []contexts.RegionItem{{Name: "us-east-1"}},
	})

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if _, ok := m.contexts.Index.RegionScopes["prod-admin-renamed-us-east-1"]; !ok {
		t.Fatalf("renamed SSO role scope missing; status=%q scopes=%#v", m.status, m.cfg.RegionScopes)
	}
}
