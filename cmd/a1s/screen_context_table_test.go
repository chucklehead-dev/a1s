package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

func testSSORegistrationCredential(id, alias string) config.Credential {
	return config.Credential{
		ID:       config.CredentialID(id),
		Alias:    alias,
		Provider: config.CredentialProviderSSORegistration,
		SSORegistration: &config.SSORegistrationCredentialProvider{
			StartURL: "https://corp.awsapps.com/start",
			Region:   "us-east-1",
		},
	}
}

func testSSORoleCredential(id, alias, registrationID string) config.Credential {
	return config.Credential{
		ID:       config.CredentialID(id),
		Alias:    alias,
		Provider: config.CredentialProviderSSORole,
		SSORole: &config.SSORoleCredentialProvider{
			RegistrationCredentialID: config.CredentialID(registrationID),
			AccountID:                "123456789012",
			AccountName:              "Production",
			RoleName:                 "Administrator Access",
		},
	}
}

func seedCredentialPassphrase(t *testing.T, m *model) {
	t.Helper()
	if err := m.store.Creds.SetPassphrase("test-passphrase"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
}

func TestBuiltInCommandCredentialsOpensContextTable(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.overlay = overlayTypePalette
	setResourceTypePrompt(&m, "credentials")

	cmd := m.resourceType.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("context table should open synchronously")
	}
	if m.overlay != overlayNone || m.state != screenContextTable {
		t.Fatalf("state/overlay = %v/%v, want context table screen", m.state, m.overlay)
	}
	if m.contextTable.kind != contextTableCredentials {
		t.Fatalf("context table kind = %v, want credentials", m.contextTable.kind)
	}
	if got := m.contextTable.view(&m); !strings.Contains(got, "sdk") || !strings.Contains(got, "default SDK chain") {
		t.Fatalf("credential table missing sdk context:\n%s", got)
	}
}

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

func TestContextTableCreationKeysStayTableScoped(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 's', Text: "s"})

	if cmd == nil {
		t.Fatal("SDK create key should focus the alias input")
	}
	if m.state != screenContextTable || m.overlay != overlayNone {
		t.Fatalf("state/overlay = %v/%v, want context table screen", m.state, m.overlay)
	}
	if m.contextTable.mode != contextTableModeSDKPrompt || !m.contextTable.forms.sdk.Focused(contextSDKAliasField) {
		t.Fatal("context table should enter SDK credential prompt with alias focused")
	}
}

func TestContextTableAssumeRolePromptTabAndShiftTabMoveFocus(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})

	if !m.contextTable.forms.assumeRole.Focused(contextAssumeRoleAliasField) {
		t.Fatal("assume-role prompt should start on alias")
	}
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyTab})
	if !m.contextTable.forms.assumeRole.Focused(contextAssumeRoleSourceField) {
		t.Fatal("tab should move focus to source credential")
	}
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Text: "shift+tab"})
	if !m.contextTable.forms.assumeRole.Focused(contextAssumeRoleAliasField) {
		t.Fatal("shift-tab should move focus back to alias")
	}
}

func TestContextTableResourcesEnterActivatesSelectedTarget(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(2)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("selecting a target should start a resource list load")
	}
	if m.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed", m.overlay)
	}
	if m.activeGroupScopeID != "both" {
		t.Fatalf("activeGroupScopeID = %q, want both", m.activeGroupScopeID)
	}
	if got := m.cfg.ActiveScope; got != (config.ActiveScope{Kind: config.ScopeKindGroup, ID: "both", ResourceType: "AWS::S3::Bucket"}) {
		t.Fatalf("activeTarget = %#v", got)
	}
}

func TestContextTableScopeAliasFitsAvailableWidth(t *testing.T) {
	m := commandPaletteTargetModel(t)
	longAlias := "very-long-production-east-alias"
	m.cfg.RegionScopes[0].Alias = longAlias
	_ = m.openContextTable(contextTableResources)
	m.contextTable.setSize(120, 10)

	cols := m.contextTable.columns()
	if got := cols[0].Width; got <= 28 {
		t.Fatalf("alias column width = %d, want wider than old hard cap", got)
	}
	if got, want := cols[0].Width, len(longAlias)+1; got < want {
		t.Fatalf("alias column width = %d, want at least %d", got, want)
	}
}

func TestContextTableSpaceTogglesCurrentTargetMark(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)

	cmd := m.contextTable.update(&m, spaceKey())

	if cmd != nil {
		t.Fatal("marking should not issue a command")
	}
	if got := m.contextTable.markCount(); got != 1 {
		t.Fatalf("mark count = %d, want 1", got)
	}
	if got := m.contextTable.rows[0][0]; got != "*" {
		t.Fatalf("mark cell = %q, want *", got)
	}
	if !m.contextTable.marks.Marked(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) {
		t.Fatalf("missing mark for east resource context")
	}
}

func TestContextTableCtrlSpaceMarksRangeFromNearestMarkedRow(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(0)
	_ = m.contextTable.update(&m, spaceKey())
	m.contextTable.tbl.SetCursor(2)

	_ = m.contextTable.update(&m, ctrlSpaceKey())

	if got := m.contextTable.markCount(); got != 3 {
		t.Fatalf("mark count = %d, want 3", got)
	}
	for i := 0; i < 3; i++ {
		if got := m.contextTable.rows[i][0]; got != "*" {
			t.Fatalf("row %d mark cell = %q, want *", i, got)
		}
	}
}

func TestContextTableCtrlBackslashClearsMarks(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	_ = m.contextTable.update(&m, spaceKey())
	m.contextTable.tbl.SetCursor(1)
	_ = m.contextTable.update(&m, spaceKey())

	_ = m.contextTable.update(&m, ctrlBackslashKey())

	if got := m.contextTable.markCount(); got != 0 {
		t.Fatalf("mark count = %d, want 0", got)
	}
	if got := m.contextTable.rows[0][0]; got == "*" {
		t.Fatalf("first cell after clearing last mark = %q, want unmarked alias cell", got)
	}
	if got := m.contextTable.rows[0][1]; got != "region" {
		t.Fatalf("second cell after clearing last mark = %q, want region kind", got)
	}
}

func TestContextTableGroupKeyPromptsFromMarkedRegionScopes(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	_ = m.contextTable.update(&m, spaceKey())
	m.contextTable.tbl.SetCursor(1)
	_ = m.contextTable.update(&m, spaceKey())

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})

	if cmd == nil {
		t.Fatal("group prompt should return the alias input focus command")
	}
	if m.contextTable.mode != contextTableModeGroupPrompt {
		t.Fatal("context table should enter group prompt mode")
	}
	want := []config.RegionScopeID{"east", "west"}
	if got := m.contextTable.groupIDs; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("group members = %v, want %v", got, want)
	}
}

func TestContextTableGroupKeyUsesSelectedResourceWhenNoMarks(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(1)

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})

	if got := m.contextTable.groupIDs; len(got) != 1 || got[0] != "west" {
		t.Fatalf("group members = %v, want selected west", got)
	}
}

func TestContextTableGroupSubmitPersistsScopeAliasReservation(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	_ = m.contextTable.update(&m, spaceKey())
	m.contextTable.tbl.SetCursor(1)
	_ = m.contextTable.update(&m, spaceKey())
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	m.contextTable.forms.group.SetValue(contextGroupAliasField, "east-west")

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("group creation should complete synchronously")
	}
	if m.contextTable.mode == contextTableModeGroupPrompt {
		t.Fatal("group prompt should close after create")
	}
	if !strings.Contains(m.status, "created group scope east-west") {
		t.Fatalf("status = %q, want created group scope", m.status)
	}
	ref, ok := m.contextIndex.ScopeByAlias("east-west")
	if !ok || ref.Kind != config.ScopeKindGroup {
		t.Fatalf("created group alias did not resolve: ref=%#v ok=%v", ref, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(stored.GroupScopes); got != 2 {
		t.Fatalf("stored group contexts = %d, want 2", got)
	}
	created := stored.GroupScopes[1]
	if created.ID != "east-west" || created.Alias != "east-west" {
		t.Fatalf("created group = %#v", created)
	}
	if got := created.RegionScopeIDs; len(got) != 2 || got[0] != "east" || got[1] != "west" {
		t.Fatalf("created group members = %v, want east/west", got)
	}
	foundReservation := false
	for _, reservation := range stored.ScopeAliasReservations {
		if reservation.Alias == "east-west" && reservation.OwnerKind == config.AliasOwnerGroupScope && reservation.OwnerID == "east-west" {
			foundReservation = true
		}
	}
	if !foundReservation {
		t.Fatalf("stored alias reservations missing east-west group owner: %#v", stored.ScopeAliasReservations)
	}
}

func TestContextTableGroupSubmitRejectsAliasConflict(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	m.contextTable.forms.group.SetValue(contextGroupAliasField, "east")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeGroupPrompt {
		t.Fatal("group prompt should stay open after alias conflict")
	}
	if !strings.Contains(m.status, "alias already exists") {
		t.Fatalf("status = %q, want alias conflict", m.status)
	}
	if got := len(m.cfg.GroupScopes); got != 1 {
		t.Fatalf("group contexts = %d, want unchanged", got)
	}
}

func TestContextTableSDKSubmitPersistsCredential(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 's', Text: "s"})
	m.contextTable.forms.sdk.SetValue(contextSDKAliasField, "dev-sdk")
	m.contextTable.forms.sdk.SetValue(contextSDKProfileField, "dev-profile")

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("SDK credential creation should complete synchronously")
	}
	if m.contextTable.mode == contextTableModeSDKPrompt {
		t.Fatal("SDK prompt should close after create")
	}
	if !strings.Contains(m.status, "created SDK credential dev-sdk") {
		t.Fatalf("status = %q, want created SDK credential", m.status)
	}
	cc, ok := m.contextIndex.Credentials["dev-sdk"]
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
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 's', Text: "s"})
	m.contextTable.forms.sdk.SetValue(contextSDKAliasField, "sdk")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeSDKPrompt {
		t.Fatal("SDK prompt should stay open after alias conflict")
	}
	if !strings.Contains(m.status, "credential alias already exists") {
		t.Fatalf("status = %q, want alias conflict", m.status)
	}
	if got := len(m.cfg.Credentials); got != 1 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}

func TestContextTableAssumeRoleSubmitPersistsCredential(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleAliasField, "audit-admin")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceField, "sdk")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleRoleARNField, "arn:aws:iam::123456789012:role/Audit")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSessionNameField, "a1s-audit")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleDurationSecondsField, "1800")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleExternalIDField, "external")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleMFASerialField, "arn:aws:iam::123456789012:mfa/operator")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceIdentityField, "operator")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleTagsField, "project=a1s,env=prod")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleTransitiveTagKeysField, "project")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRolePolicyField, `{"Version":"2012-10-17","Statement":[]}`)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("assume-role credential creation should complete synchronously")
	}
	if m.contextTable.mode == contextTableModeAssumeRolePrompt {
		t.Fatal("assume-role prompt should close after create")
	}
	if !strings.Contains(m.status, "created assume-role credential audit-admin") {
		t.Fatalf("status = %q, want created assume-role credential", m.status)
	}
	cc, ok := m.contextIndex.Credentials["audit-admin"]
	if !ok {
		t.Fatal("created credential context missing from context index")
	}
	if cc.Provider != config.CredentialProviderAssumeRole || cc.AssumeRole == nil {
		t.Fatalf("created credential context = %#v", cc)
	}
	if cc.AssumeRole.SourceCredentialID != "sdk" ||
		cc.AssumeRole.RoleARN != "arn:aws:iam::123456789012:role/Audit" ||
		cc.AssumeRole.SessionName != "a1s-audit" ||
		cc.AssumeRole.ExternalID != "external" ||
		cc.AssumeRole.SerialNumber != "arn:aws:iam::123456789012:mfa/operator" ||
		cc.AssumeRole.SourceIdentity != "operator" ||
		cc.AssumeRole.DurationSeconds != 1800 {
		t.Fatalf("created assume-role payload = %#v", cc.AssumeRole)
	}
	if got := cc.AssumeRole.Tags; len(got) != 2 || got[0] != (config.CredentialTag{Key: "project", Value: "a1s"}) || got[1] != (config.CredentialTag{Key: "env", Value: "prod"}) {
		t.Fatalf("tags = %#v", got)
	}
	if got := cc.AssumeRole.TransitiveTagKeys; len(got) != 1 || got[0] != "project" {
		t.Fatalf("transitive tag keys = %#v", got)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	created := stored.Credentials[len(stored.Credentials)-1]
	if created.ID != "audit-admin" || created.Alias != "audit-admin" || created.AssumeRole == nil || created.AssumeRole.SourceCredentialID != "sdk" {
		t.Fatalf("stored credential context = %#v", created)
	}
}

func TestContextTableAssumeRoleRejectsUnknownSourceCredential(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleAliasField, "audit-admin")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceField, "missing")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleRoleARNField, "arn:aws:iam::123456789012:role/Audit")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeAssumeRolePrompt {
		t.Fatal("assume-role prompt should stay open after validation error")
	}
	if !strings.Contains(m.status, "unknown source credential") {
		t.Fatalf("status = %q, want unknown source credential", m.status)
	}
	if got := len(m.cfg.Credentials); got != 1 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}

func TestContextTableAssumeRoleRejectsInvalidNestedDuration(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials, config.Credential{
		ID:       "first-assume",
		Alias:    "first-assume",
		Provider: config.CredentialProviderAssumeRole,
		AssumeRole: &config.AssumeRoleCredentialProvider{
			SourceCredentialID: "sdk",
			RoleARN:            "arn:aws:iam::123456789012:role/First",
		},
	})
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleAliasField, "nested")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleSourceField, "first-assume")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleRoleARNField, "arn:aws:iam::123456789012:role/Nested")
	m.contextTable.forms.assumeRole.SetValue(contextAssumeRoleDurationSecondsField, "7200")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeAssumeRolePrompt {
		t.Fatal("assume-role prompt should stay open after validation error")
	}
	if !strings.Contains(m.status, "durationSeconds cannot exceed 3600") {
		t.Fatalf("status = %q, want nested duration validation", m.status)
	}
	if got := len(m.cfg.Credentials); got != 2 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
}

func TestContextTableSSORoleCreatesMarkedCredentials(t *testing.T) {
	m := commandPaletteTargetModel(t)
	seedCredentialPassphrase(t, &m)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.cfg.Credentials = append(m.cfg.Credentials, testSSORegistrationCredential("corp-sso", "corp"))
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.tbl.SetCursor(len(m.cfg.Credentials) - 1)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'o', Text: "o"})
	if cmd == nil {
		t.Fatal("opening SSO role creation should start loading account/role rows")
	}
	if m.contextTable.mode != contextTableModeA1SSSOAccountRoles || !m.contextTable.ssoRoleFlow.load.Active() || m.contextTable.ssoRoleFlow.selectedSso != "corp-sso" {
		t.Fatalf("picker state = mode %v loading %v selected %q", m.contextTable.mode, m.contextTable.ssoRoleFlow.load.Active(), m.contextTable.ssoRoleFlow.selectedSso)
	}
	refreshedCreds := config.SSOCreds{
		ClientID:            "client",
		ClientSecret:        "secret",
		RegistrationExpires: time.Now().Add(time.Hour),
		AccessToken:         "new-access",
		RefreshToken:        "new-refresh",
		TokenExpires:        time.Now().Add(time.Hour),
	}
	_ = m.contextTable.update(&m, ssoAccountRolesLoadedMsg{
		ssoRegistrationID: "corp-sso",
		fingerprint:       ssoRegistrationFingerprint("corp-sso", *m.cfg.Credentials[1].SSORegistration),
		creds:             refreshedCreds,
		items: []accountRoleItem{
			{accountID: "123456789012", accountName: "Production", roleName: "Administrator Access"},
			{accountID: "210987654321", accountName: "Shared Services", roleName: "Read Only"},
		},
	})
	if m.contextTable.ssoRoleFlow.load.Active() || m.spinnerActive {
		t.Fatal("loaded account/role rows should clear loading state")
	}
	if len(m.contextTable.ssoRoleFlow.rows) != 2 || m.contextTable.ssoRoleFlow.rows[0].exists || m.contextTable.ssoRoleFlow.rows[1].exists {
		t.Fatalf("loaded rows = %#v, want two creatable rows", m.contextTable.ssoRoleFlow.rows)
	}
	m.contextTable.ssoRoleFlow.tbl.SetMarks(map[string]struct{}{
		m.contextTable.ssoRoleFlow.rows[0].accountRoleKey(): {},
		m.contextTable.ssoRoleFlow.rows[1].accountRoleKey(): {},
	})
	if got := m.creds.SSORegistrations["corp-sso"]; got.AccessToken != "new-access" || got.RefreshToken != "new-refresh" {
		t.Fatalf("refreshed SSO creds were not persisted before credential creation: %#v", got)
	}

	cmd = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("SSO role credential creation should complete synchronously")
	}
	if m.contextTable.mode == contextTableModeA1SSSOAccountRoles {
		t.Fatal("SSO role picker should close after create")
	}
	cc, ok := m.contextIndex.Credentials["production-administrator-access"]
	if !ok {
		t.Fatalf("production credential context missing from context index; status=%q rows=%#v marks=%#v contexts=%#v", m.status, m.contextTable.ssoRoleFlow.rows, m.contextTable.ssoRoleFlow.tbl.Marks(), m.cfg.Credentials)
	}
	if cc.Provider != config.CredentialProviderSSORole || cc.SSORole == nil {
		t.Fatalf("created credential context = %#v", cc)
	}
	if cc.SSORole.RegistrationCredentialID != "corp-sso" || cc.SSORole.AccountID != "123456789012" || cc.SSORole.AccountName != "Production" || cc.SSORole.RoleName != "Administrator Access" {
		t.Fatalf("created SSO role payload = %#v", cc.SSORole)
	}
	if _, ok := m.contextIndex.Credentials["shared-services-read-only"]; !ok {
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
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.tbl.SetCursor(len(m.cfg.Credentials) - 1)
	if cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'o', Text: "o"}); cmd == nil {
		t.Fatal("opening SSO role creation should start streaming account/role rows")
	}
	if got := m.contextTable.loadingStatusText(); !strings.Contains(got, "SSO roles: 0 complete, 1 pending") {
		t.Fatalf("loading status = %q, want initial SSO role progress", got)
	}
	fingerprint := ssoRegistrationFingerprint("corp-sso", *m.cfg.Credentials[1].SSORegistration)

	_ = m.handleSsoAccountRolesStream(ssoAccountRolesStreamMsg{
		event: ssoAccountRolesStreamEvent{
			ssoRegistrationID: "corp-sso",
			fingerprint:       fingerprint,
			items: []accountRoleItem{{
				accountID: "123456789012", accountName: "Production", roleName: "Administrator Access",
			}},
			accountsDiscovered: 1,
			accountsCompleted:  1,
		},
	})

	if got := len(m.contextTable.ssoRoleFlow.rows); got != 1 {
		t.Fatalf("streamed rows = %d, want 1", got)
	}
	if got := m.contextTable.loadingStatusText(); !strings.Contains(got, "SSO roles: 0 complete, 1 pending") || !strings.Contains(got, "accounts 1/1") || !strings.Contains(got, "1 rows") {
		t.Fatalf("loading status after chunk = %q, want pending progress with row count", got)
	}

	_ = m.handleSsoAccountRolesStream(ssoAccountRolesStreamMsg{
		event: ssoAccountRolesStreamEvent{
			ssoRegistrationID: "corp-sso",
			fingerprint:       fingerprint,
			creds:             config.SSOCreds{AccessToken: "fresh"},
			done:              true,
		},
	})

	if m.contextTable.ssoRoleFlow.load.Active() || m.spinnerActive {
		t.Fatal("terminal stream event should clear SSO loading state")
	}
	if got := m.contextTable.loadingStatusText(); got != "" {
		t.Fatalf("loading status after done = %q, want empty", got)
	}
	if got := m.creds.SSORegistrations["corp-sso"].AccessToken; got != "fresh" {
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
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.setSize(termWidth, 6)
	m.contextTable.tbl.MoveDown(len(m.cfg.Credentials) - 1)

	if cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'o', Text: "o"}); cmd == nil {
		t.Fatal("opening SSO role creation should start loading")
	}
	fingerprint := ssoRegistrationFingerprint("corp-sso", *m.cfg.Credentials[len(m.cfg.Credentials)-1].SSORegistration)
	_ = m.handleSsoAccountRolesStream(ssoAccountRolesStreamMsg{
		event: ssoAccountRolesStreamEvent{
			ssoRegistrationID: "corp-sso",
			fingerprint:       fingerprint,
			items: []accountRoleItem{
				{accountID: "123456789012", accountName: "Production", roleName: "Administrator Access"},
				{accountID: "210987654321", accountName: "Shared Services", roleName: "Read Only"},
			},
			accountsDiscovered: 2,
			accountsCompleted:  2,
		},
	})

	if got := m.contextTable.ssoRoleFlow.tbl.Cursor(); got != 0 {
		t.Fatalf("cursor = %d, want first streamed row selected", got)
	}
	if view := m.contextTable.ssoRoleFlow.tbl.View(); !strings.Contains(view, "Production") {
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
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.tbl.SetCursor(1)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'o', Text: "o"})
	_ = m.contextTable.update(&m, ssoAccountRolesLoadedMsg{
		ssoRegistrationID: "corp-sso",
		fingerprint:       ssoRegistrationFingerprint("corp-sso", *m.cfg.Credentials[1].SSORegistration),
		items: []accountRoleItem{{
			accountID: "123456789012", accountName: "Production", roleName: "Administrator Access",
		}},
	})
	_ = m.contextTable.update(&m, spaceKey())
	if got := m.contextTable.ssoRoleFlow.tbl.MarkCount(); got != 0 {
		t.Fatalf("marks = %d, want existing row to be unmarkable", got)
	}

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeA1SSSOAccountRoles {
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
	m.contextTable.mode = contextTableModeA1SSSOAccountRoles
	m.contextTable.ssoRoleFlow.rows = []a1sAccountRoleRow{{
		registrationID:    "corp-sso",
		registrationAlias: "corp",
		item:              accountRoleItem{accountID: "123456789012", accountName: "Production", roleName: "Administrator Access"},
		alias:             "production-administrator-access",
	}}
	m.contextTable.rebuildA1SSOAccountRoleRows()

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})

	if cmd == nil {
		t.Fatal("SSO role alias prompt should focus alias input")
	}
	if m.contextTable.mode != contextTableModeA1SSOAliasPrompt || !m.contextTable.forms.rename.Focused(contextRenameAliasField) {
		t.Fatal("SSO role picker should enter alias prompt mode")
	}
	m.contextTable.forms.rename.SetValue(contextRenameAliasField, "prod-admin")
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.contextTable.mode != contextTableModeA1SSSOAccountRoles {
		t.Fatal("SSO role alias prompt should return to account/role picker")
	}
	if got := m.contextTable.ssoRoleFlow.rows[0].alias; got != "prod-admin" {
		t.Fatalf("pending SSO role alias = %q, want prod-admin", got)
	}
	if rows := m.contextTable.ssoRoleFlow.tbl.Rows(); len(rows) != 1 || rows[0][1] != "prod-admin" {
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
	fingerprint := ssoRegistrationFingerprint("corp-sso", *reg.SSORegistration)
	m.contextTable.mode = contextTableModeA1SSSOAccountRoles
	m.contextTable.ssoRoleFlow.fingerprints = map[config.CredentialID]string{"corp-sso": fingerprint}
	m.contextTable.ssoRoleFlow.load.Begin(1)
	m.contextTable.addA1SSOAccountRoleRows(&m, "corp-sso", []accountRoleItem{{
		accountID: "123456789012", accountName: "Production", roleName: "Administrator Access",
	}})
	m.contextTable.ssoRoleFlow.rows[0].alias = "renamed-admin"

	_ = m.contextTable.update(&m, ssoAccountRolesLoadedMsg{
		ssoRegistrationID: "corp-sso",
		fingerprint:       fingerprint,
		items: []accountRoleItem{
			{accountID: "123456789012", accountName: "Production", roleName: "Administrator Access"},
			{accountID: "210987654321", accountName: "Shared Services", roleName: "Read Only"},
		},
	})

	if len(m.contextTable.ssoRoleFlow.rows) != 2 {
		t.Fatalf("account/role rows = %#v, want cached row merged with one new row", m.contextTable.ssoRoleFlow.rows)
	}
	adminRows := 0
	for _, row := range m.contextTable.ssoRoleFlow.rows {
		if row.registrationID == "corp-sso" && row.item.accountID == "123456789012" && row.item.roleName == "Administrator Access" {
			adminRows++
			if row.alias != "renamed-admin" {
				t.Fatalf("merged row alias = %q, want pending rename preserved", row.alias)
			}
		}
	}
	if adminRows != 1 {
		t.Fatalf("admin row count = %d, want one merged row: %#v", adminRows, m.contextTable.ssoRoleFlow.rows)
	}
}

func TestContextTableA1SSOMarksFollowAccountRoleKeysAfterMerge(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.contextTable.mode = contextTableModeA1SSSOAccountRoles

	m.contextTable.addA1SSOAccountRoleRows(&m, "corp-sso", []accountRoleItem{{
		accountID: "200000000000", accountName: "Beta", roleName: "Administrator",
	}})
	markedKey := m.contextTable.ssoRoleFlow.rows[0].accountRoleKey()
	m.contextTable.ssoRoleFlow.tbl.SetMarks(map[string]struct{}{markedKey: {}})

	m.contextTable.addA1SSOAccountRoleRows(&m, "corp-sso", []accountRoleItem{
		{accountID: "100000000000", accountName: "Alpha", roleName: "ReadOnly"},
		{accountID: "200000000000", accountName: "Beta", roleName: "Administrator"},
	})

	rows := m.contextTable.ssoRoleFlow.tbl.Rows()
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
	_ = m.openContextTable(contextTableCredentials)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'o', Text: "o"})

	if cmd != nil {
		t.Fatal("SSO role prompt should not open without an SSO registration")
	}
	if !strings.Contains(m.status, "mark or select SSO registration") {
		t.Fatalf("status = %q, want mark or select SSO registration", m.status)
	}
	if m.contextTable.mode == contextTableModeA1SSSOAccountRoles {
		t.Fatal("SSO role prompt opened without an SSO registration")
	}
}

func TestContextTableSelectingScopeUsesLastViewedResourceType(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.state = screenContextTable
	m.overlay = overlayNone
	m.aws = nil
	m.activeTarget = config.ScopeRef{}
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""
	m.activeGroupMembers = nil
	m.browseRegionScopeID = ""
	m.cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindGroup, ID: "both", ResourceType: "AWS::S3::Bucket"}
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(0)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("selecting a scope with a remembered resource type should load resources")
	}
	if m.state != screenResourceList || m.overlay != overlayNone {
		t.Fatalf("state/overlay = %v/%v, want resource list", m.state, m.overlay)
	}
	if m.aws == nil || m.aws.typeName != "AWS::S3::Bucket" || m.browseScopeKey() != "resourceContext:east" {
		t.Fatalf("aws/scope = %#v/%q, want east S3 resource list", m.aws, m.browseScopeKey())
	}
	if got := m.cfg.ActiveScope; got != (config.ActiveScope{Kind: config.ScopeKindRegion, ID: "east", ResourceType: "AWS::S3::Bucket"}) {
		t.Fatalf("activeScope = %#v, want selected east scope with remembered type", got)
	}
}

func TestContextTableRenameActiveScopeUpdatesHeaderAndResourceTitle(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	if cmd, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}, "AWS::S3::Bucket", true); !ok {
		t.Fatal("activate east target failed")
	} else if cmd == nil {
		t.Fatal("activate east target should start resource loading")
	}
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(0)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contextTable.forms.rename.SetValue(contextRenameAliasField, "renamed-east")

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if got := m.headerContextValue(); !strings.Contains(got, "renamed-east") {
		t.Fatalf("header context = %q, want renamed scope alias", got)
	}
	if got := m.resourceListTitle(); !strings.Contains(got, "renamed-east") {
		t.Fatalf("resource list title = %q, want renamed scope alias", got)
	}
}

func TestGroupHeaderShowsDistinctCredentialAccountRegionCounts(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.activeGroupScopeID = "both"
	m.activeGroupMembers = []*resourceContextRuntime{
		{
			context: config.RegionScope{ID: "east-a", CredentialID: "prod", Region: "us-east-1"},
			identity: credentialIdentity{
				CredentialID: "prod",
				AccountID:    "111111111111",
			},
		},
		{
			context: config.RegionScope{ID: "east-b", CredentialID: "prod", Region: "us-east-1"},
			identity: credentialIdentity{
				CredentialID: "prod",
				AccountID:    "111111111111",
			},
		},
		{
			context: config.RegionScope{ID: "west", CredentialID: "shared", Region: "us-west-2"},
			identity: credentialIdentity{
				CredentialID: "shared",
				AccountID:    "222222222222",
			},
		},
	}

	if got := m.headerCredentialValue(); got != "2 credentials" {
		t.Fatalf("credential header = %q, want 2 credentials", got)
	}
	if got := m.headerAccountValue(); got != "2 accounts" {
		t.Fatalf("account header = %q, want 2 accounts", got)
	}
	if got := m.headerRegionValue(); got != "2 regions" {
		t.Fatalf("region header = %q, want 2 regions", got)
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
	_ = m.openContextTable(contextTableResources)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'r', Text: "r"})
	_ = m.contextTable.view(&m)
	credentialRow := -1
	for i, id := range m.contextTable.regionFlow.credentialIDs {
		if id == "prod-admin" {
			credentialRow = i
			break
		}
	}
	if credentialRow < 0 {
		t.Fatalf("renamed SSO role credential missing from scope credential rows: %v", m.contextTable.regionFlow.credentialIDs)
	}
	m.contextTable.regionFlow.credentialTbl.SetCursor(credentialRow)
	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("selecting renamed SSO role credential should start region loading")
	}
	_ = m.contextTable.view(&m)
	fingerprint := credentialContextFingerprint(m.cfg, "prod-admin")
	_ = m.contextTable.update(&m, credentialRegionsLoadedMsg{
		credentialContextID: "prod-admin",
		fingerprint:         fingerprint,
		items:               []regionItem{{name: "us-east-1"}},
	})

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if _, ok := m.contextIndex.RegionScopes["prod-admin-renamed-us-east-1"]; !ok {
		t.Fatalf("renamed SSO role scope missing; status=%q scopes=%#v", m.status, m.cfg.RegionScopes)
	}
}

func TestContextTableResourceSubmitPersistsSingleRegionScope(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	openResourceRegionPickerForSDK(t, &m, []regionItem{
		{name: "us-east-2", optStatus: "ENABLED_BY_DEFAULT"},
	})

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("resource context creation should complete synchronously")
	}
	if m.contextTable.mode.resourceContextFlow() {
		t.Fatal("resource context picker should close after create")
	}
	ref, ok := m.contextIndex.ScopeByAlias("sdk-us-east-2")
	if !ok || ref.Kind != config.ScopeKindRegion {
		t.Fatalf("created target alias did not resolve: ref=%#v ok=%v", ref, ok)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	created := stored.RegionScopes[len(stored.RegionScopes)-1]
	if created.ID != "sdk-us-east-2" || created.Alias != "sdk-us-east-2" || created.CredentialID != "sdk" || created.Region != "us-east-2" {
		t.Fatalf("stored resource context = %#v", created)
	}
	foundReservation := false
	for _, reservation := range stored.ScopeAliasReservations {
		if reservation.Alias == "sdk-us-east-2" && reservation.OwnerKind == config.AliasOwnerRegionScope && reservation.OwnerID == "sdk-us-east-2" {
			foundReservation = true
		}
	}
	if !foundReservation {
		t.Fatalf("stored alias reservations missing sdk-us-east-2: %#v", stored.ScopeAliasReservations)
	}
}

func TestContextTableResourceSubmitCreatesGroupForMultipleRegions(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	openResourceRegionPickerForSDK(t, &m, []regionItem{
		{name: "us-east-2", optStatus: "ENABLED_BY_DEFAULT"},
		{name: "us-west-1", optStatus: "ENABLED"},
	})
	m.contextTable.regionFlow.regionTbl.SetMarks(map[string]struct{}{
		"us-east-2": {},
		"us-west-1": {},
	})

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !strings.Contains(m.status, "created 2 region scope(s) and group sdk-group") {
		t.Fatalf("status = %q, want multi-region create status", m.status)
	}
	group, ok := m.contextIndex.GroupScopes["sdk-group"]
	if !ok {
		t.Fatal("created group missing from context index")
	}
	if got := group.RegionScopeIDs; len(got) != 2 || got[0] != "sdk-us-east-2" || got[1] != "sdk-us-west-1" {
		t.Fatalf("group members = %v, want sdk-us-east-2/sdk-us-west-1", got)
	}
	stored, err := m.store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	createdGroup := stored.GroupScopes[len(stored.GroupScopes)-1]
	if createdGroup.ID != "sdk-group" || createdGroup.Alias != "sdk-group" {
		t.Fatalf("stored group = %#v", createdGroup)
	}
}

func TestContextTableResourceSubmitCreatesScopesForMultipleCredentialRegionUnion(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials, config.Credential{
		ID:       "ops",
		Alias:    "ops",
		Provider: config.CredentialProviderSDKProfile,
		SDKProfile: &config.SDKProfileCredentialProvider{
			Profile: "ops",
		},
	})
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	if cmd := m.contextTable.openResourceRegionPicker(&m, []config.CredentialID{"sdk", "ops"}); cmd == nil {
		t.Fatal("selecting multiple credentials should start region discovery")
	}

	_ = m.contextTable.update(&m, credentialRegionsLoadedMsg{
		credentialContextID: "sdk",
		fingerprint:         credentialContextFingerprint(m.cfg, "sdk"),
		items: []regionItem{
			{name: "us-east-1", optStatus: "ENABLED_BY_DEFAULT"},
			{name: "us-west-2", optStatus: "ENABLED"},
		},
	})
	_ = m.contextTable.update(&m, credentialRegionsLoadedMsg{
		credentialContextID: "ops",
		fingerprint:         credentialContextFingerprint(m.cfg, "ops"),
		items: []regionItem{
			{name: "eu-west-1", optStatus: "ENABLED"},
			{name: "us-west-2", optStatus: "ENABLED"},
		},
	})
	if m.contextTable.regionFlow.load.Active() || m.spinnerActive {
		t.Fatal("loaded region rows should clear loading state after all selected credentials finish")
	}
	if got := []string{m.contextTable.regionFlow.regions[0].name, m.contextTable.regionFlow.regions[1].name, m.contextTable.regionFlow.regions[2].name}; strings.Join(got, ",") != "eu-west-1,us-east-1,us-west-2" {
		t.Fatalf("region union = %v, want alphabetical union", got)
	}
	m.contextTable.regionFlow.regionTbl.SetMarks(map[string]struct{}{
		"eu-west-1": {},
		"us-west-2": {},
	})

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !strings.Contains(m.status, "created 3 region scope(s) and group selected-group") {
		t.Fatalf("status = %q, want multi-credential create status", m.status)
	}
	group, ok := m.contextIndex.GroupScopes["selected-group"]
	if !ok {
		t.Fatal("created multi-credential group missing from context index")
	}
	wantMembers := []config.RegionScopeID{"ops-eu-west-1", "ops-us-west-2", "sdk-us-west-2"}
	if len(group.RegionScopeIDs) != len(wantMembers) {
		t.Fatalf("group members = %v, want %v", group.RegionScopeIDs, wantMembers)
	}
	gotMembers := make(map[config.RegionScopeID]struct{}, len(group.RegionScopeIDs))
	for _, id := range group.RegionScopeIDs {
		gotMembers[id] = struct{}{}
	}
	for _, id := range wantMembers {
		if _, ok := gotMembers[id]; !ok {
			t.Fatalf("group members = %v, want %v", group.RegionScopeIDs, wantMembers)
		}
	}
	if _, ok := m.contextIndex.RegionScopes["sdk-eu-west-1"]; ok {
		t.Fatal("created sdk-eu-west-1 even though sdk did not report eu-west-1")
	}
}

func TestContextTableResourceRegionMarksFollowKeysAfterMerge(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	if cmd := m.contextTable.openResourceRegionPicker(&m, []config.CredentialID{"sdk"}); cmd == nil {
		t.Fatal("selecting a credential should start region discovery")
	}

	m.contextTable.addResourceRegionItems("sdk", []regionItem{{name: "us-west-2"}})
	m.contextTable.regionFlow.regionTbl.SetMarks(map[string]struct{}{"us-west-2": {}})

	m.contextTable.addResourceRegionItems("sdk", []regionItem{
		{name: "us-east-1"},
		{name: "us-west-2"},
	})

	rows := m.contextTable.regionFlow.regionTbl.Rows()
	if len(rows) != 2 {
		t.Fatalf("rows = %#v, want two region rows", rows)
	}
	if rows[0][1] != "us-east-1" || rows[0][0] != "" {
		t.Fatalf("first row = %#v, want unmarked us-east-1 row", rows[0])
	}
	if rows[1][1] != "us-west-2" || rows[1][0] != "*" {
		t.Fatalf("second row = %#v, want marked us-west-2 row after resort", rows[1])
	}
}

func TestContextTableRegionPickerActivityTracksPendingCredentials(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials, config.Credential{
		ID:       "ops",
		Alias:    "ops",
		Provider: config.CredentialProviderSDKProfile,
		SDKProfile: &config.SDKProfileCredentialProvider{
			Profile: "ops",
		},
	})
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	if cmd := m.contextTable.openResourceRegionPicker(&m, []config.CredentialID{"sdk", "ops"}); cmd == nil {
		t.Fatal("selecting multiple credentials should start region discovery")
	}
	if got := m.contextTable.loadingStatusText(); !strings.Contains(got, "regions: 0 complete, 2 pending") {
		t.Fatalf("loading status = %q, want initial region progress", got)
	}

	_ = m.contextTable.update(&m, credentialRegionsLoadedMsg{
		credentialContextID: "sdk",
		fingerprint:         credentialContextFingerprint(m.cfg, "sdk"),
		items: []regionItem{
			{name: "us-east-1", optStatus: "ENABLED_BY_DEFAULT"},
		},
	})

	if got := m.contextTable.loadingStatusText(); !strings.Contains(got, "regions: 1 complete, 1 pending") || !strings.Contains(got, "1 regions") {
		t.Fatalf("loading status after first result = %q, want partial region progress", got)
	}

	_ = m.contextTable.update(&m, credentialRegionsLoadedMsg{
		credentialContextID: "ops",
		fingerprint:         credentialContextFingerprint(m.cfg, "ops"),
		items: []regionItem{
			{name: "us-west-2", optStatus: "ENABLED"},
		},
	})

	if m.contextTable.regionFlow.load.Active() || m.spinnerActive {
		t.Fatal("final region result should clear loading state")
	}
	if got := m.contextTable.loadingStatusText(); got != "" {
		t.Fatalf("loading status after done = %q, want empty", got)
	}
}

func TestContextTableResourceSubmitRejectsAliasConflict(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.RegionScopes = append(m.cfg.RegionScopes, config.RegionScope{
		ID:           "existing-east-2",
		Alias:        "sdk-us-east-2",
		CredentialID: "sdk",
		Region:       "us-east-2",
	})
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	openResourceRegionPickerForSDK(t, &m, []regionItem{
		{name: "us-east-2", optStatus: "ENABLED_BY_DEFAULT"},
	})

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !m.contextTable.mode.resourceContextFlow() {
		t.Fatal("resource context picker should stay open after alias conflict")
	}
	if !strings.Contains(m.status, "scope alias already exists") {
		t.Fatalf("status = %q, want alias conflict", m.status)
	}
	if got := len(m.cfg.RegionScopes); got != 3 {
		t.Fatalf("resource contexts = %d, want unchanged", got)
	}
}

func TestContextTableSelectingContextWithoutTypeOpensTypePickerForContext(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.ActiveScope = config.ActiveScope{}
	m.activeTarget = config.ScopeRef{}
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""
	m.activeGroupMembers = nil
	m.browseRegionScopeID = ""
	m.aws = nil
	m.state = screenResourceType
	m.overlay = overlayNone
	m.typeCache = map[string][]list.Item{}
	m.providers.types = func(*awsSession) typeLister {
		return &fakeTypeLister{items: []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}}
	}
	_ = m.resourceType.showCommands(&m)
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(0)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("selecting a context without a type should start loading resource types")
	}
	if m.overlay != overlayNone || m.state != screenResourceType {
		t.Fatalf("overlay/state = %v/%v, want command palette screen", m.overlay, m.state)
	}
	if m.activeRegionScope == nil || m.browseScopeKey() != "resourceContext:east" {
		t.Fatalf("active context/scope = %#v/%q, want east resource context", m.activeRegionScope, m.browseScopeKey())
	}
	if m.aws == nil || m.aws.typeName != "" {
		t.Fatalf("aws session = %#v, want selected context with no type", m.aws)
	}
	if !m.resourceType.prompt.Focused() {
		t.Fatal("resource type picker should be focused for typing")
	}
	if !batchProduces(cmd, func(msg tea.Msg) bool {
		loaded, ok := msg.(resourceTypesLoadedMsg)
		return ok && loaded.scopeKey == "resourceContext:east" && len(loaded.items) == 1
	}) {
		t.Fatal("selection command did not load resource types for the selected context")
	}
}

func TestContextTableCredentialChallengeForTypeSelectionRetriesPicker(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.ActiveScope = config.ActiveScope{}
	m.activeTarget = config.ScopeRef{}
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""
	m.activeGroupMembers = nil
	m.browseRegionScopeID = ""
	m.aws = nil
	m.state = screenResourceType
	m.overlay = overlayNone
	m.typeCache = map[string][]list.Item{}
	m.providers.types = func(*awsSession) typeLister {
		return &fakeTypeLister{items: []list.Item{resourceTypeItem{typeName: "AWS::S3::Bucket"}}}
	}
	m.contextRuntime = newContextRuntime(m.contextIndex, &fakeCredentialResolver{
		err: credentialChallengeError{
			CredentialID: "sdk",
			Kind:         credentialChallengeMFA,
			Err:          errStub("MFA required"),
		},
	})
	_ = m.resourceType.showCommands(&m)
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(0)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("credential challenge should not load resource types yet")
	}
	if m.overlay != overlayCredentialPrompt {
		t.Fatalf("overlay = %v, want credential prompt", m.overlay)
	}
	if m.status != "" {
		t.Fatalf("status = %q, want prompt to remain the active feedback", m.status)
	}
	retry := m.credentialPrompt.retry
	if retry.kind != credentialRetryActivateTargetForTypeSelection || retry.target != (config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) {
		t.Fatalf("retry = %#v, want type-selection activation", retry)
	}

	m.contextRuntime = newContextRuntime(m.contextIndex, &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}})
	cmd = m.retryCredentialChallenge(retry)

	if cmd == nil {
		t.Fatal("retry should enter the resource-type picker and load types")
	}
	if m.state != screenResourceType || m.overlay != overlayNone {
		t.Fatalf("state=%v overlay=%v, want resource-type screen", m.state, m.overlay)
	}
	if m.activeRegionScope == nil || m.activeRegionScope.id() != "east" {
		t.Fatalf("activeRegionScope = %#v, want east", m.activeRegionScope)
	}
	if m.aws == nil || m.aws.typeName != "" {
		t.Fatalf("aws session = %#v, want selected context with no type", m.aws)
	}
}

func TestContextTableResourceRegionPickerUsesCacheOnlyBeforeRefresh(t *testing.T) {
	m := commandPaletteTargetModel(t)
	scopeStore, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	m.scopeStore = scopeStore
	fingerprint := credentialContextFingerprint(m.cfg, "sdk")
	if err := m.scopeStore.PutCredentialRegions("sdk", fingerprint, []scopecache.Region{{
		Name:      "eu-central-1",
		OptStatus: "ENABLED",
	}}); err != nil {
		t.Fatal(err)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'r', Text: "r"})

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("selecting a credential should start region refresh")
	}
	if !m.contextTable.regionFlow.load.Active() {
		t.Fatal("region picker should still be refreshing cached rows")
	}
	if got := m.contextTable.regionFlow.regions; len(got) != 1 || got[0].name != "eu-central-1" {
		t.Fatalf("cached region rows = %#v, want eu-central-1 only", got)
	}

	m2 := commandPaletteTargetModel(t)
	m2 = step(m2, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m2.openContextTable(contextTableResources)
	_ = m2.contextTable.update(&m2, tea.KeyPressMsg{Code: 'r', Text: "r"})
	_ = m2.contextTable.update(&m2, tea.KeyPressMsg{Code: tea.KeyEnter})

	if got := m2.contextTable.regionFlow.regions; len(got) != 0 {
		t.Fatalf("uncached picker should not show default regions, got %#v", got)
	}
}

func TestContextTableDeleteResourceUpdatesGroups(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)
	m.contextTable.tbl.SetCursor(0)

	confirmContextDelete(t, &m)

	if _, ok := m.contextIndex.RegionScopes["east"]; ok {
		t.Fatal("deleted resource context still exists")
	}
	group, ok := m.contextIndex.GroupScopes["both"]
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
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.tbl.SetCursor(0)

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
	m.creds.SSORegistrations = map[config.CredentialID]config.SSOCreds{
		"corp-sso": {AccessToken: "access", TokenExpires: time.Now().Add(time.Hour)},
	}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.tbl.SetCursor(1)

	confirmContextDelete(t, &m)

	if _, ok := m.contextIndex.Credentials["corp-sso"]; ok {
		t.Fatal("deleted SSO registration credential still exists")
	}
	if _, ok := m.contextIndex.Credentials["corp-admin"]; ok {
		t.Fatal("SSO role credential still exists after registration delete")
	}
	if _, ok := m.contextIndex.RegionScopes["corp-east"]; ok {
		t.Fatal("resource context backed by deleted credential still exists")
	}
	if _, ok := m.creds.SSORegistrations["corp-sso"]; ok {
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

func TestContextTableRenameCredentialAlias(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableCredentials)

	cmd := m.contextTable.update(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	if cmd == nil {
		t.Fatal("rename prompt should focus alias input")
	}
	if m.contextTable.mode != contextTableModeRenamePrompt || !m.contextTable.forms.rename.Focused(contextRenameAliasField) {
		t.Fatal("context table should enter rename prompt mode")
	}
	m.contextTable.forms.rename.SetValue(contextRenameAliasField, "platform-sdk")
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	cc, ok := m.contextIndex.Credentials["sdk"]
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
	_ = m.openContextTable(contextTableCredentials)
	m.contextTable.tbl.SetCursor(1)

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contextTable.forms.rename.SetValue(contextRenameAliasField, "corp-login")
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	ctx, ok := m.contextIndex.Credentials["corp-sso"]
	if !ok || ctx.Alias != "corp-login" {
		t.Fatalf("SSO registration alias = %#v ok=%v, want corp-login", ctx, ok)
	}
}

func TestContextTableRenameResourceAndGroupAliases(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contextTableResources)

	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contextTable.forms.rename.SetValue(contextRenameAliasField, "primary-east")
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	ref, ok := m.contextIndex.ScopeByAlias("primary-east")
	if !ok || ref != (config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) {
		t.Fatalf("resource target alias resolve = %#v ok=%v", ref, ok)
	}

	m.contextTable.tbl.SetCursor(2)
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: 'R', Text: "R"})
	m.contextTable.forms.rename.SetValue(contextRenameAliasField, "primary-both")
	_ = m.contextTable.update(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	ref, ok = m.contextIndex.ScopeByAlias("primary-both")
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

func TestContextTableRegionCredentialChallengeOpensPrompt(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.state = screenContextTable
	m.overlay = overlayNone
	m.contextTable.mode = contextTableModeResourceRegionPicker
	m.contextTable.regionFlow.selectedCred = "sdk"
	m.contextTable.regionFlow.fingerprint = credentialContextFingerprint(m.cfg, "sdk")
	m.contextTable.regionFlow.load.Begin(1)
	m.spinnerActive = true

	_ = m.contextTable.update(&m, credentialRegionsLoadErrMsg{
		credentialContextID: "sdk",
		fingerprint:         m.contextTable.regionFlow.fingerprint,
		err: credentialChallengeError{
			CredentialID: "sdk",
			Kind:         credentialChallengeMFA,
			Err:          errStub("MFA required"),
		},
	})

	if m.overlay != overlayCredentialPrompt {
		t.Fatalf("overlay = %v, want credential prompt", m.overlay)
	}
	if m.credentialPrompt.challenge.Kind != credentialChallengeMFA || m.credentialPrompt.retry.kind != credentialRetryResourceRegions {
		t.Fatalf("credential prompt = %#v retry=%#v", m.credentialPrompt.challenge, m.credentialPrompt.retry)
	}
	if m.contextTable.regionFlow.load.Active() || m.spinnerActive {
		t.Fatal("credential challenge should clear region loading state")
	}
}

func openResourceRegionPickerForSDK(t *testing.T, m *model, items []regionItem) {
	t.Helper()
	_ = m.openContextTable(contextTableResources)
	if cmd := m.contextTable.update(m, tea.KeyPressMsg{Code: 'r', Text: "r"}); cmd != nil {
		t.Fatal("resource credential selector should open synchronously")
	}
	if m.contextTable.mode != contextTableModeResourceCredentialSelect {
		t.Fatal("resource creation should start by selecting a credential")
	}
	cmd := m.contextTable.update(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("selecting a credential should start region discovery")
	}
	if m.contextTable.mode != contextTableModeResourceRegionPicker || m.contextTable.regionFlow.selectedCred != "sdk" {
		t.Fatalf("resource picker state = mode %v selected %q", m.contextTable.mode, m.contextTable.regionFlow.selectedCred)
	}
	m.contextTable.update(m, credentialRegionsLoadedMsg{
		credentialContextID: "sdk",
		fingerprint:         credentialContextFingerprint(m.cfg, "sdk"),
		items:               items,
	})
	if m.contextTable.regionFlow.load.Active() || m.spinnerActive {
		t.Fatal("loaded region rows should clear loading state")
	}
}

func confirmContextDelete(t *testing.T, m *model) {
	t.Helper()
	if cmd := m.contextTable.update(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}); cmd != nil {
		t.Fatal("delete prompt should open synchronously")
	}
	if m.contextTable.mode != contextTableModeDeletePrompt {
		t.Fatal("delete prompt did not open")
	}
	_ = m.contextTable.update(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.contextTable.mode == contextTableModeDeletePrompt {
		t.Fatal("delete prompt should close after confirm")
	}
}
