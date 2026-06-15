package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/scopecache"
)

func TestContextTableResourceSubmitPersistsSingleRegionScope(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	openResourceRegionPickerForSDK(t, &m, []contexts.RegionItem{
		{Name: "us-east-2", OptStatus: "ENABLED_BY_DEFAULT"},
	})

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd != nil {
		t.Fatal("resource context creation should complete synchronously")
	}
	if m.contexts.Table.Mode.ResourceContextFlow() {
		t.Fatal("resource context picker should close after create")
	}
	ref, ok := m.contexts.Index.ScopeByAlias("sdk-us-east-2")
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
	openResourceRegionPickerForSDK(t, &m, []contexts.RegionItem{
		{Name: "us-east-2", OptStatus: "ENABLED_BY_DEFAULT"},
		{Name: "us-west-1", OptStatus: "ENABLED"},
	})
	m.contexts.Table.RegionFlow.RegionTbl.SetMarks(map[string]struct{}{
		"us-east-2": {},
		"us-west-1": {},
	})

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !strings.Contains(m.status, "created 2 region scope(s) and group sdk-group") {
		t.Fatalf("status = %q, want multi-region create status", m.status)
	}
	group, ok := m.contexts.Index.GroupScopes["sdk-group"]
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
	_ = m.openContextTable(contexts.TableResources)
	if cmd := m.contexts.OpenResourceRegionPicker(&m, []config.CredentialID{"sdk", "ops"}); cmd == nil {
		t.Fatal("selecting multiple credentials should start region discovery")
	}

	_ = m.contexts.UpdateTable(&m, contexts.CredentialRegionsLoadedMsg{
		CredentialContextID: "sdk",
		Fingerprint:         contexts.CredentialContextFingerprint(m.cfg, "sdk"),
		Items: []contexts.RegionItem{
			{Name: "us-east-1", OptStatus: "ENABLED_BY_DEFAULT"},
			{Name: "us-west-2", OptStatus: "ENABLED"},
		},
	})
	_ = m.contexts.UpdateTable(&m, contexts.CredentialRegionsLoadedMsg{
		CredentialContextID: "ops",
		Fingerprint:         contexts.CredentialContextFingerprint(m.cfg, "ops"),
		Items: []contexts.RegionItem{
			{Name: "eu-west-1", OptStatus: "ENABLED"},
			{Name: "us-west-2", OptStatus: "ENABLED"},
		},
	})
	if m.contexts.Table.RegionFlow.Load.Active() || m.spinnerActive {
		t.Fatal("loaded region rows should clear loading state after all selected credentials finish")
	}
	if got := []string{m.contexts.Table.RegionFlow.Regions[0].Name, m.contexts.Table.RegionFlow.Regions[1].Name, m.contexts.Table.RegionFlow.Regions[2].Name}; strings.Join(got, ",") != "eu-west-1,us-east-1,us-west-2" {
		t.Fatalf("region union = %v, want alphabetical union", got)
	}
	m.contexts.Table.RegionFlow.RegionTbl.SetMarks(map[string]struct{}{
		"eu-west-1": {},
		"us-west-2": {},
	})

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !strings.Contains(m.status, "created 3 region scope(s) and group selected-group") {
		t.Fatalf("status = %q, want multi-credential create status", m.status)
	}
	group, ok := m.contexts.Index.GroupScopes["selected-group"]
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
	if _, ok := m.contexts.Index.RegionScopes["sdk-eu-west-1"]; ok {
		t.Fatal("created sdk-eu-west-1 even though sdk did not report eu-west-1")
	}
}

func TestContextTableRegionPickerRunsConcurrentSSORoleRegionLoads(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.cfg.Credentials = append(m.cfg.Credentials,
		testSSORegistrationCredential("corp-sso", "corp"),
		testSSORoleCredential("dev-admin", "dev-admin", "corp-sso"),
		testSSORoleCredential("stage-admin", "stage-admin", "corp-sso"),
		testSSORoleCredential("prod-admin", "prod-admin", "corp-sso"),
	)
	m.contexts.Creds = config.Creds{
		SSORegistrations: map[config.CredentialID]config.SSOCreds{
			"corp-sso": validSSOCreds(),
		},
	}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("refresh context runtime: %v", issues)
	}
	m.contexts.Runtime = contexts.NewRuntime(m.contexts.Index, contexts.NewCredentialResolver(m.contexts.Index, m.contexts.Creds))
	m.contexts.Session.Loaders.Regions = func(contexts.CredentialResolution) awsclient.RegionLister {
		return &fakeRegionLister{items: []contexts.RegionItem{{Name: "us-east-1", OptStatus: "ENABLED_BY_DEFAULT"}}}
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	if cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'r', Text: "r"}); cmd != nil {
		t.Fatal("resource credential selector should open synchronously")
	}
	if m.contexts.Table.Mode != contexts.TableModeResourceCredentialSelect {
		t.Fatalf("mode = %v, want resource credential selector", m.contexts.Table.Mode)
	}
	for i, id := range m.contexts.Table.RegionFlow.CredentialIDs {
		switch id {
		case "dev-admin", "stage-admin", "prod-admin":
			m.contexts.Table.RegionFlow.CredentialTbl.SetCursor(i)
			_ = m.contexts.UpdateTable(&m, spaceKey())
		}
	}

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("selecting SSO role credentials should start region loading")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("region load command returned %T, want tea.BatchMsg", msg)
	}
	if got, want := len(batch), 4; got != want {
		t.Fatalf("batched commands = %d, want busy command plus three region loads", got)
	}
	out := make(chan tea.Msg, len(batch)-1)
	var wg sync.WaitGroup
	for _, run := range batch[1:] {
		wg.Add(1)
		go func(run tea.Cmd) {
			defer wg.Done()
			out <- run()
		}(run)
	}
	wg.Wait()
	close(out)

	loaded := 0
	for msg := range out {
		loadedMsg, ok := msg.(contexts.CredentialRegionsLoadedMsg)
		if !ok {
			if errMsg, ok := msg.(contexts.CredentialRegionsLoadErrMsg); ok {
				t.Fatalf("region load for %q failed: %v", errMsg.CredentialContextID, errMsg.Err)
			}
			t.Fatalf("region load returned %T (%#v), want CredentialRegionsLoadedMsg", msg, msg)
		}
		loaded++
		_ = m.contexts.UpdateTable(&m, loadedMsg)
	}
	if loaded != 3 {
		t.Fatalf("loaded credential regions = %d, want 3", loaded)
	}
	if m.contexts.Table.RegionFlow.Load.Active() || m.spinnerActive {
		t.Fatal("all concurrent region loads should clear loading state")
	}
	if got := m.contexts.Table.RegionFlow.Regions; len(got) != 1 || got[0].Name != "us-east-1" {
		t.Fatalf("region rows = %#v, want deduped us-east-1", got)
	}
}

func TestContextTableResourceRegionMarksFollowKeysAfterMerge(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	if cmd := m.contexts.OpenResourceRegionPicker(&m, []config.CredentialID{"sdk"}); cmd == nil {
		t.Fatal("selecting a credential should start region discovery")
	}

	m.contexts.Table.AddResourceRegionItems("sdk", []contexts.RegionItem{{Name: "us-west-2"}})
	m.contexts.Table.RegionFlow.RegionTbl.SetMarks(map[string]struct{}{"us-west-2": {}})

	m.contexts.Table.AddResourceRegionItems("sdk", []contexts.RegionItem{
		{Name: "us-east-1"},
		{Name: "us-west-2"},
	})

	rows := m.contexts.Table.RegionFlow.RegionTbl.Rows()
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
	_ = m.openContextTable(contexts.TableResources)
	if cmd := m.contexts.OpenResourceRegionPicker(&m, []config.CredentialID{"sdk", "ops"}); cmd == nil {
		t.Fatal("selecting multiple credentials should start region discovery")
	}
	if got := m.contexts.TableActivityText(); !strings.Contains(got, "regions: 0 complete, 2 pending") {
		t.Fatalf("loading status = %q, want initial region progress", got)
	}

	_ = m.contexts.UpdateTable(&m, contexts.CredentialRegionsLoadedMsg{
		CredentialContextID: "sdk",
		Fingerprint:         contexts.CredentialContextFingerprint(m.cfg, "sdk"),
		Items: []contexts.RegionItem{
			{Name: "us-east-1", OptStatus: "ENABLED_BY_DEFAULT"},
		},
	})

	if got := m.contexts.TableActivityText(); !strings.Contains(got, "regions: 1 complete, 1 pending") || !strings.Contains(got, "1 regions") {
		t.Fatalf("loading status after first result = %q, want partial region progress", got)
	}

	_ = m.contexts.UpdateTable(&m, contexts.CredentialRegionsLoadedMsg{
		CredentialContextID: "ops",
		Fingerprint:         contexts.CredentialContextFingerprint(m.cfg, "ops"),
		Items: []contexts.RegionItem{
			{Name: "us-west-2", OptStatus: "ENABLED"},
		},
	})

	if m.contexts.Table.RegionFlow.Load.Active() || m.spinnerActive {
		t.Fatal("final region result should clear loading state")
	}
	if got := m.contexts.TableActivityText(); got != "" {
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
	openResourceRegionPickerForSDK(t, &m, []contexts.RegionItem{
		{Name: "us-east-2", OptStatus: "ENABLED_BY_DEFAULT"},
	})

	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !m.contexts.Table.Mode.ResourceContextFlow() {
		t.Fatal("resource context picker should stay open after alias conflict")
	}
	if !strings.Contains(m.status, "scope alias already exists") {
		t.Fatalf("status = %q, want alias conflict", m.status)
	}
	if got := len(m.cfg.RegionScopes); got != 3 {
		t.Fatalf("resource contexts = %d, want unchanged", got)
	}
}

func TestContextTableResourceRegionPickerUsesCacheOnlyBeforeRefresh(t *testing.T) {
	m := commandPaletteTargetModel(t)
	scopeStore, err := scopecache.Open(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	m.scopeStore = scopeStore
	m.contexts.Session.ScopeCache = scopeStore // keep the Session mirror on the same pointer
	fingerprint := contexts.CredentialContextFingerprint(m.cfg, "sdk")
	if err := m.scopeStore.PutCredentialRegions("sdk", fingerprint, []scopecache.Region{{
		Name:      "eu-central-1",
		OptStatus: "ENABLED",
	}}); err != nil {
		t.Fatal(err)
	}
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m.openContextTable(contexts.TableResources)
	_ = m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: 'r', Text: "r"})

	cmd := m.contexts.UpdateTable(&m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("selecting a credential should start region refresh")
	}
	if !m.contexts.Table.RegionFlow.Load.Active() {
		t.Fatal("region picker should still be refreshing cached rows")
	}
	if got := m.contexts.Table.RegionFlow.Regions; len(got) != 1 || got[0].Name != "eu-central-1" {
		t.Fatalf("cached region rows = %#v, want eu-central-1 only", got)
	}

	m2 := commandPaletteTargetModel(t)
	m2 = step(m2, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	_ = m2.openContextTable(contexts.TableResources)
	_ = m2.contexts.UpdateTable(&m2, tea.KeyPressMsg{Code: 'r', Text: "r"})
	_ = m2.contexts.UpdateTable(&m2, tea.KeyPressMsg{Code: tea.KeyEnter})

	if got := m2.contexts.Table.RegionFlow.Regions; len(got) != 0 {
		t.Fatalf("uncached picker should not show default regions, got %#v", got)
	}
}

func TestContextTableRegionCredentialChallengeOpensPrompt(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m.state = screenContextTable
	m.overlay = overlayNone
	m.contexts.Table.Mode = contexts.TableModeResourceRegionPicker
	m.contexts.Table.RegionFlow.SelectedCred = "sdk"
	m.contexts.Table.RegionFlow.Fingerprint = contexts.CredentialContextFingerprint(m.cfg, "sdk")
	m.contexts.Table.RegionFlow.Load.Begin(1)
	m.spinnerActive = true

	_ = m.contexts.UpdateTable(&m, contexts.CredentialRegionsLoadErrMsg{
		CredentialContextID: "sdk",
		Fingerprint:         m.contexts.Table.RegionFlow.Fingerprint,
		Err: contexts.ChallengeError{
			CredentialID: "sdk",
			Kind:         contexts.ChallengeMFA,
			Err:          errStub("MFA required"),
		},
	})

	if m.overlay != overlayCredentialPrompt {
		t.Fatalf("overlay = %v, want credential prompt", m.overlay)
	}
	if m.contexts.CredPrompt.Challenge.Kind != contexts.ChallengeMFA || m.contexts.CredPrompt.Retry.Kind != contexts.RetryResourceRegions {
		t.Fatalf("credential prompt = %#v retry=%#v", m.contexts.CredPrompt.Challenge, m.contexts.CredPrompt.Retry)
	}
	if m.contexts.Table.RegionFlow.Load.Active() || m.spinnerActive {
		t.Fatal("credential challenge should clear region loading state")
	}
}

func openResourceRegionPickerForSDK(t *testing.T, m *model, items []contexts.RegionItem) {
	t.Helper()
	_ = m.openContextTable(contexts.TableResources)
	if cmd := m.contexts.UpdateTable(m, tea.KeyPressMsg{Code: 'r', Text: "r"}); cmd != nil {
		t.Fatal("resource credential selector should open synchronously")
	}
	if m.contexts.Table.Mode != contexts.TableModeResourceCredentialSelect {
		t.Fatal("resource creation should start by selecting a credential")
	}
	cmd := m.contexts.UpdateTable(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("selecting a credential should start region discovery")
	}
	if m.contexts.Table.Mode != contexts.TableModeResourceRegionPicker || m.contexts.Table.RegionFlow.SelectedCred != "sdk" {
		t.Fatalf("resource picker state = mode %v selected %q", m.contexts.Table.Mode, m.contexts.Table.RegionFlow.SelectedCred)
	}
	m.contexts.UpdateTable(m, contexts.CredentialRegionsLoadedMsg{
		CredentialContextID: "sdk",
		Fingerprint:         contexts.CredentialContextFingerprint(m.cfg, "sdk"),
		Items:               items,
	})
	if m.contexts.Table.RegionFlow.Load.Active() || m.spinnerActive {
		t.Fatal("loaded region rows should clear loading state")
	}
}
