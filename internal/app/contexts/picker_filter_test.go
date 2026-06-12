package contexts

// Tests for the '/' filter on the SSO role picker, credential picker, and
// region picker. These are mode-level tests: they verify that filter narrows
// the visible table, that selection respects the filtered view, that esc
// clears the filter query before closing the prompt entry, and that the filter
// resets when the picker is reopened.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// keyRune returns a tea.KeyPressMsg for a single printable rune.
func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// keyCode returns a tea.KeyPressMsg for a special key code (no text).
func keyCode(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

// --- SSO role picker (TableModeA1SSSOAccountRoles) ---

// ssoRolePickerFixture builds a Component with a populated SSO role picker
// ready for filter testing. Rows are injected directly — no live AWS calls.
func ssoRolePickerFixture(t *testing.T) (*Component, *fakeHost) {
	t.Helper()
	cfg := config.Config{
		Credentials: []config.Credential{
			{ID: "reg1", Provider: config.CredentialProviderSSORegistration, Alias: "myorg"},
		},
	}
	c, h := newContextsFixture(cfg, config.Creds{})

	// Inject rows directly so the picker is populated without an AWS call.
	c.Table.SSORoleFlow.Rows = []AccountRoleRow{
		{RegistrationID: "reg1", RegistrationAlias: "myorg", Item: AccountRoleItem{AccountID: "111", AccountName: "Prod", RoleName: "Admin"}, Alias: "prod-admin"},
		{RegistrationID: "reg1", RegistrationAlias: "myorg", Item: AccountRoleItem{AccountID: "222", AccountName: "Dev", RoleName: "ReadOnly"}, Alias: "dev-readonly"},
		{RegistrationID: "reg1", RegistrationAlias: "myorg", Item: AccountRoleItem{AccountID: "333", AccountName: "Staging", RoleName: "Admin"}, Alias: "staging-admin"},
	}
	c.Table.Mode = TableModeA1SSSOAccountRoles
	c.Table.SSORoleFlow.RebuildRows(&c.Table)
	return c, h
}

func ssoRoleUpdate(c *Component, h *fakeHost, msg tea.KeyPressMsg) tea.Cmd {
	return c.updateA1SSSOAccountRoles(h, msg)
}

func TestSSORolePickerFilterNarrowsRows(t *testing.T) {
	c, h := ssoRolePickerFixture(t)
	s := &c.Table

	if got := s.SSORoleFlow.Tbl.Rows(); len(got) != 3 {
		t.Fatalf("want 3 rows before filter, got %d", len(got))
	}

	// Open the filter with '/'.
	ssoRoleUpdate(c, h, keyRune('/'))
	if !s.SSORoleFlow.Filter.Active() {
		t.Fatal("filter should be active after '/'")
	}

	// Type "admin" — should leave 2 rows (prod-admin and staging-admin).
	for _, ch := range "admin" {
		ssoRoleUpdate(c, h, keyRune(ch))
	}
	rows := s.SSORoleFlow.Tbl.Rows()
	if len(rows) != 2 {
		t.Fatalf("want 2 rows after filter 'admin', got %d: %v", len(rows), rows)
	}
}

func TestSSORolePickerFilterEscClearsQueryFirst(t *testing.T) {
	c, h := ssoRolePickerFixture(t)
	s := &c.Table

	// Open filter and type something.
	ssoRoleUpdate(c, h, keyRune('/'))
	for _, ch := range "dev" {
		ssoRoleUpdate(c, h, keyRune(ch))
	}
	if len(s.SSORoleFlow.Tbl.Rows()) != 1 {
		t.Fatalf("want 1 row after filter 'dev'")
	}

	// First esc: clears the query but filter entry remains active.
	ssoRoleUpdate(c, h, keyCode(tea.KeyEscape))
	if s.SSORoleFlow.Filter.Query() != "" {
		t.Error("first esc should clear the filter query")
	}
	if !s.SSORoleFlow.Filter.Active() {
		t.Error("filter entry should still be active after first esc (query cleared)")
	}
	// All 3 rows should be visible again.
	if got := s.SSORoleFlow.Tbl.Rows(); len(got) != 3 {
		t.Fatalf("want 3 rows after first esc, got %d", len(got))
	}

	// Second esc: closes the filter entry.
	ssoRoleUpdate(c, h, keyCode(tea.KeyEscape))
	if s.SSORoleFlow.Filter.Active() {
		t.Error("second esc should close the filter entry")
	}
}

func TestSSORolePickerFilterEscOnEmptyClosesEntry(t *testing.T) {
	c, h := ssoRolePickerFixture(t)
	s := &c.Table

	// Open filter, type nothing, esc immediately.
	ssoRoleUpdate(c, h, keyRune('/'))
	if !s.SSORoleFlow.Filter.Active() {
		t.Fatal("filter should be active after '/'")
	}
	ssoRoleUpdate(c, h, keyCode(tea.KeyEscape))
	if s.SSORoleFlow.Filter.Active() {
		t.Error("esc on empty filter should close filter entry")
	}
	// Mode should still be A1SSSOAccountRoles (esc on empty filter does not
	// cancel the whole picker — that requires pressing esc while filter is closed).
	if s.Mode != TableModeA1SSSOAccountRoles {
		t.Errorf("mode should remain A1SSSOAccountRoles, got %v", s.Mode)
	}
}

func TestSSORolePickerEnterCommitsFilter(t *testing.T) {
	c, h := ssoRolePickerFixture(t)
	s := &c.Table

	ssoRoleUpdate(c, h, keyRune('/'))
	for _, ch := range "admin" {
		ssoRoleUpdate(c, h, keyRune(ch))
	}
	// enter while filter active commits (closes prompt entry, keeps query active).
	ssoRoleUpdate(c, h, keyCode(tea.KeyEnter))
	if s.SSORoleFlow.Filter.Active() {
		t.Error("enter should close the filter prompt entry (commit)")
	}
	if s.SSORoleFlow.Filter.Query() != "admin" {
		t.Errorf("query should remain 'admin' after commit, got %q", s.SSORoleFlow.Filter.Query())
	}
	// Rows should still be filtered.
	if got := s.SSORoleFlow.Tbl.Rows(); len(got) != 2 {
		t.Fatalf("want 2 filtered rows after commit, got %d", len(got))
	}
}

func TestSSORolePickerFilterResetOnReopenResetsState(t *testing.T) {
	c, _ := ssoRolePickerFixture(t)
	s := &c.Table

	// Set a filter query and open the entry.
	ssoRoleUpdate(c, &fakeHost{cfg: config.Config{}, comp: c}, keyRune('/'))
	for _, ch := range "admin" {
		ssoRoleUpdate(c, &fakeHost{cfg: config.Config{}, comp: c}, keyRune(ch))
	}
	if s.SSORoleFlow.Filter.Query() != "admin" {
		t.Fatal("filter query not set")
	}

	// Reset (simulates what open() does on reopen).
	s.SSORoleFlow.Filter.Reset()
	if s.SSORoleFlow.Filter.Active() {
		t.Error("filter should be closed after reset")
	}
	if s.SSORoleFlow.Filter.Query() != "" {
		t.Errorf("filter query should be empty after reset, got %q", s.SSORoleFlow.Filter.Query())
	}
}

func TestSSOPickerTextEntryFocusedWhileFilterActive(t *testing.T) {
	c, h := ssoRolePickerFixture(t)

	if c.TableTextEntryFocused() {
		t.Error("text entry should not be focused before filter is opened")
	}

	ssoRoleUpdate(c, h, keyRune('/'))
	if !c.Table.SSORoleFlow.Filter.Active() {
		t.Fatal("filter should be active after '/'")
	}
	if !c.TableTextEntryFocused() {
		t.Error("TableTextEntryFocused should be true while SSO filter is active")
	}
}

// --- credential picker (TableModeResourceCredentialSelect) ---

func credPickerFixture(t *testing.T) (*Component, *fakeHost) {
	t.Helper()
	cfg := config.Config{
		Credentials: []config.Credential{
			{ID: "sdk-prod", Alias: "prod", Provider: config.CredentialProviderSDKProfile},
			{ID: "sdk-dev", Alias: "dev", Provider: config.CredentialProviderSDKProfile},
			{ID: "sdk-staging", Alias: "staging", Provider: config.CredentialProviderSDKProfile},
		},
		RegionScopes: []config.RegionScope{
			{ID: "prod-east", Alias: "prod-east", CredentialID: "sdk-prod", Region: "us-east-1"},
		},
	}
	c, h := newContextsFixture(cfg, config.Creds{})
	// Open the credential select picker.
	_ = c.openResourceCredentialSelect(h)
	return c, h
}

func credPickerUpdate(c *Component, h *fakeHost, msg tea.KeyPressMsg) tea.Cmd {
	return c.updateRegionScopeFlow(h, msg)
}

func TestCredPickerFilterNarrowsRows(t *testing.T) {
	c, h := credPickerFixture(t)
	s := &c.Table

	if s.Mode != TableModeResourceCredentialSelect {
		t.Fatalf("want CredentialSelect mode, got %v", s.Mode)
	}
	if got := s.RegionFlow.CredentialTbl.Rows(); len(got) != 3 {
		t.Fatalf("want 3 credential rows, got %d", len(got))
	}

	// Open filter and type "prod".
	credPickerUpdate(c, h, keyRune('/'))
	if !s.RegionFlow.CredentialFilter.Active() {
		t.Fatal("credential filter should be active after '/'")
	}
	for _, ch := range "prod" {
		credPickerUpdate(c, h, keyRune(ch))
	}
	rows := s.RegionFlow.CredentialTbl.Rows()
	if len(rows) != 1 {
		t.Fatalf("want 1 row after filter 'prod', got %d: %v", len(rows), rows)
	}
}

func TestCredPickerFilterEscClearsQueryFirst(t *testing.T) {
	c, h := credPickerFixture(t)
	s := &c.Table

	credPickerUpdate(c, h, keyRune('/'))
	for _, ch := range "dev" {
		credPickerUpdate(c, h, keyRune(ch))
	}
	if len(s.RegionFlow.CredentialTbl.Rows()) != 1 {
		t.Fatalf("want 1 row after filter 'dev'")
	}

	// First esc clears query.
	credPickerUpdate(c, h, keyCode(tea.KeyEscape))
	if s.RegionFlow.CredentialFilter.Query() != "" {
		t.Error("first esc should clear filter query")
	}
	if !s.RegionFlow.CredentialFilter.Active() {
		t.Error("filter entry should still be active after first esc")
	}
	if got := s.RegionFlow.CredentialTbl.Rows(); len(got) != 3 {
		t.Fatalf("want 3 rows after first esc, got %d", len(got))
	}

	// Second esc closes filter entry.
	credPickerUpdate(c, h, keyCode(tea.KeyEscape))
	if s.RegionFlow.CredentialFilter.Active() {
		t.Error("second esc should close filter entry")
	}
}

func TestCredPickerTextEntryFocusedWhileFilterActive(t *testing.T) {
	c, h := credPickerFixture(t)

	if c.TableTextEntryFocused() {
		t.Error("text entry should not be focused before filter is opened")
	}
	credPickerUpdate(c, h, keyRune('/'))
	if !c.TableTextEntryFocused() {
		t.Error("TableTextEntryFocused should be true while credential filter is active")
	}
}

// --- region picker (TableModeResourceRegionPicker) ---

func regionPickerFixture(t *testing.T) (*Component, *fakeHost) {
	t.Helper()
	cfg := config.Config{
		Credentials: []config.Credential{
			{ID: "sdk-prod", Alias: "prod", Provider: config.CredentialProviderSDKProfile},
		},
		RegionScopes: []config.RegionScope{
			{ID: "prod-east", Alias: "prod-east", CredentialID: "sdk-prod", Region: "us-east-1"},
		},
	}
	c, h := newContextsFixture(cfg, config.Creds{})

	// Open region picker directly (bypass credential select; no live AWS calls).
	_ = c.Table.RegionFlow.openRegionPicker(c, h, []config.CredentialID{"sdk-prod"})
	// Inject region rows directly.
	c.Table.AddResourceRegionItems("sdk-prod", []RegionItem{
		{Name: "us-east-1"},
		{Name: "us-west-2"},
		{Name: "eu-west-1"},
		{Name: "ap-northeast-1"},
	})
	return c, h
}

func regionPickerUpdate(c *Component, h *fakeHost, msg tea.KeyPressMsg) tea.Cmd {
	return c.updateRegionScopeFlow(h, msg)
}

func TestRegionPickerFilterNarrowsRows(t *testing.T) {
	c, h := regionPickerFixture(t)
	s := &c.Table

	if s.Mode != TableModeResourceRegionPicker {
		t.Fatalf("want RegionPicker mode, got %v", s.Mode)
	}
	if got := s.RegionFlow.RegionTbl.Rows(); len(got) != 4 {
		t.Fatalf("want 4 region rows, got %d", len(got))
	}

	// Open filter and type "us-" — should keep 2 rows.
	regionPickerUpdate(c, h, keyRune('/'))
	if !s.RegionFlow.RegionFilter.Active() {
		t.Fatal("region filter should be active after '/'")
	}
	for _, ch := range "us-" {
		regionPickerUpdate(c, h, keyRune(ch))
	}
	rows := s.RegionFlow.RegionTbl.Rows()
	if len(rows) != 2 {
		t.Fatalf("want 2 rows after filter 'us-', got %d: %v", len(rows), rows)
	}
}

func TestRegionPickerFilterEscClearsQueryFirst(t *testing.T) {
	c, h := regionPickerFixture(t)
	s := &c.Table

	regionPickerUpdate(c, h, keyRune('/'))
	for _, ch := range "eu" {
		regionPickerUpdate(c, h, keyRune(ch))
	}
	if len(s.RegionFlow.RegionTbl.Rows()) != 1 {
		t.Fatalf("want 1 row after filter 'eu'")
	}

	// First esc: clears query.
	regionPickerUpdate(c, h, keyCode(tea.KeyEscape))
	if s.RegionFlow.RegionFilter.Query() != "" {
		t.Error("first esc should clear region filter query")
	}
	if !s.RegionFlow.RegionFilter.Active() {
		t.Error("filter entry should still be active after first esc")
	}
	if got := s.RegionFlow.RegionTbl.Rows(); len(got) != 4 {
		t.Fatalf("want 4 rows after first esc, got %d", len(got))
	}

	// Second esc: closes filter entry, stays on region picker.
	regionPickerUpdate(c, h, keyCode(tea.KeyEscape))
	if s.RegionFlow.RegionFilter.Active() {
		t.Error("second esc should close filter entry")
	}
	if s.Mode != TableModeResourceRegionPicker {
		t.Errorf("second esc in filter should stay on region picker, got mode %v", s.Mode)
	}
}

func TestRegionPickerFilterResetOnReopen(t *testing.T) {
	c, h := regionPickerFixture(t)
	s := &c.Table

	// Set a filter query.
	regionPickerUpdate(c, h, keyRune('/'))
	for _, ch := range "eu" {
		regionPickerUpdate(c, h, keyRune(ch))
	}
	if s.RegionFlow.RegionFilter.Query() != "eu" {
		t.Fatal("filter query should be 'eu'")
	}

	// Reopen the region picker — filter should reset.
	_ = s.RegionFlow.openRegionPicker(c, h, []config.CredentialID{"sdk-prod"})
	if s.RegionFlow.RegionFilter.Active() {
		t.Error("filter should be closed after reopen")
	}
	if s.RegionFlow.RegionFilter.Query() != "" {
		t.Errorf("filter query should be empty after reopen, got %q", s.RegionFlow.RegionFilter.Query())
	}
}

func TestRegionPickerTextEntryFocusedWhileFilterActive(t *testing.T) {
	c, h := regionPickerFixture(t)

	if c.TableTextEntryFocused() {
		t.Error("text entry should not be focused before filter is opened")
	}
	regionPickerUpdate(c, h, keyRune('/'))
	if !c.TableTextEntryFocused() {
		t.Error("TableTextEntryFocused should be true while region filter is active")
	}
}
