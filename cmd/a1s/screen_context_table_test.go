package main

import (
	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/chucklehead-dev/a1s/internal/config"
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
	if m.contexts.Table.Kind != contexts.TableCredentials {
		t.Fatalf("context table kind = %v, want credentials", m.contexts.Table.Kind)
	}
	if got := m.contexts.TableView(&m); !strings.Contains(got, "sdk") || !strings.Contains(got, "default SDK chain") {
		t.Fatalf("credential table missing sdk context:\n%s", got)
	}
}

func TestContextTableCreationKeysStayTableScoped(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableCredentials)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 's', Text: "s"})

	if cmd == nil {
		t.Fatal("SDK create key should start profile discovery")
	}
	if m.state != screenContextTable || m.overlay != overlayNone {
		t.Fatalf("state/overlay = %v/%v, want context table screen", m.state, m.overlay)
	}
	if m.contexts.Table.Mode != contexts.TableModeSDKProfilePicker {
		t.Fatal("context table should enter the SDK profile picker")
	}

	// 'm' inside the picker falls through to the manual two-field form.
	if cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'm', Text: "m"}); cmd == nil {
		t.Fatal("manual entry key should focus the alias input")
	}
	if m.contexts.Table.Mode != contexts.TableModeSDKPrompt || !m.contexts.Table.Forms.SDK.Focused(contexts.SDKAliasField) {
		t.Fatal("context table should enter SDK credential prompt with alias focused")
	}
}

func TestContextTableResourcesEnterActivatesSelectedTarget(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(2)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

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
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.SetTableSize(120, 10)

	cols := m.contexts.Table.Columns()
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
	_ = m.openContextTable(contexts.TableResources)

	cmd := m.contexts.UpdateTable(&m, spaceKey())

	if cmd != nil {
		t.Fatal("marking should not issue a command")
	}
	if got := m.contexts.Table.MarkCount(); got != 1 {
		t.Fatalf("mark count = %d, want 1", got)
	}
	if got := m.contexts.Table.Rows[0][0]; got != "*" {
		t.Fatalf("mark cell = %q, want *", got)
	}
	if !m.contexts.Table.Marks.Marked(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) {
		t.Fatalf("missing mark for east resource context")
	}
}

func TestContextTableCtrlSpaceMarksRangeFromNearestMarkedRow(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(0)
	_ = m.contexts.UpdateTable(&m, spaceKey())
	m.contexts.Table.Tbl.SetCursor(2)

	_ = m.contexts.UpdateTable(&m, ctrlSpaceKey())

	if got := m.contexts.Table.MarkCount(); got != 3 {
		t.Fatalf("mark count = %d, want 3", got)
	}
	for i := 0; i < 3; i++ {
		if got := m.contexts.Table.Rows[i][0]; got != "*" {
			t.Fatalf("row %d mark cell = %q, want *", i, got)
		}
	}
}

func TestContextTableCtrlBackslashClearsMarks(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	_ = m.contexts.UpdateTable(&m, spaceKey())
	m.contexts.Table.Tbl.SetCursor(1)
	_ = m.contexts.UpdateTable(&m, spaceKey())

	_ = m.contexts.UpdateTable(&m, ctrlBackslashKey())

	if got := m.contexts.Table.MarkCount(); got != 0 {
		t.Fatalf("mark count = %d, want 0", got)
	}
	if got := m.contexts.Table.Rows[0][0]; got == "*" {
		t.Fatalf("first cell after clearing last mark = %q, want unmarked alias cell", got)
	}
	if got := m.contexts.Table.Rows[0][1]; got != "region" {
		t.Fatalf("second cell after clearing last mark = %q, want region kind", got)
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
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(0)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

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

func TestGroupHeaderShowsDistinctCredentialAccountRegionCounts(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.activeGroupScopeID = "both"
	m.activeGroupMembers = []*contexts.RegionRuntime{
		{
			Context: config.RegionScope{ID: "east-a", CredentialID: "prod", Region: "us-east-1"},
			Identity: contexts.CredentialIdentity{
				CredentialID: "prod",
				AccountID:    "111111111111",
			},
		},
		{
			Context: config.RegionScope{ID: "east-b", CredentialID: "prod", Region: "us-east-1"},
			Identity: contexts.CredentialIdentity{
				CredentialID: "prod",
				AccountID:    "111111111111",
			},
		},
		{
			Context: config.RegionScope{ID: "west", CredentialID: "shared", Region: "us-west-2"},
			Identity: contexts.CredentialIdentity{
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
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(0)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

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
	m.contexts.Runtime = contexts.NewRuntime(m.contexts.Index, &fakeCredentialResolver{
		err: contexts.ChallengeError{
			CredentialID: "sdk",
			Kind:         contexts.ChallengeMFA,
			Err:          errStub("MFA required"),
		},
	})
	_ = m.resourceType.showCommands(&m)
	_ = m.openContextTable(contexts.TableResources)
	m.contexts.Table.Tbl.SetCursor(0)

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("credential challenge should not load resource types yet")
	}
	if m.overlay != overlayCredentialPrompt {
		t.Fatalf("overlay = %v, want credential prompt", m.overlay)
	}
	if m.status != "" {
		t.Fatalf("status = %q, want prompt to remain the active feedback", m.status)
	}
	retry := m.contexts.CredPrompt.Retry
	if retry.Kind != contexts.RetryActivateTargetForTypeSelection || retry.Target != (config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}) {
		t.Fatalf("retry = %#v, want type-selection activation", retry)
	}

	m.contexts.Runtime = contexts.NewRuntime(m.contexts.Index, &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}})
	cmd = m.contexts.RetryCredentialChallenge(&m, retry)

	if cmd == nil {
		t.Fatal("retry should enter the resource-type picker and load types")
	}
	if m.state != screenResourceType || m.overlay != overlayNone {
		t.Fatalf("state=%v overlay=%v, want resource-type screen", m.state, m.overlay)
	}
	if m.activeRegionScope == nil || m.activeRegionScope.ID() != "east" {
		t.Fatalf("activeRegionScope = %#v, want east", m.activeRegionScope)
	}
	if m.aws == nil || m.aws.typeName != "" {
		t.Fatalf("aws session = %#v, want selected context with no type", m.aws)
	}
}
