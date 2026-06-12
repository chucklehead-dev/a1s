package contexts

// Package-boundary tests for the SDK profile picker: discovery loader command
// behaviour, open/loaded routing with the generation stale-guard, alias
// defaulting + exists detection, submit (single and marked), the manual-entry
// fallback round-trip, filter narrowing, and cancel.

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// sdkPickerConfig is a minimal valid config with one existing SDK credential
// bound to the "dev" profile, so exists detection and alias dedupe have
// something to collide with.
func sdkPickerConfig() config.Config {
	return config.Config{
		Version: config.CurrentConfigVersion,
		Credentials: []config.Credential{
			{
				ID:         "dev",
				Alias:      "dev",
				Provider:   config.CredentialProviderSDKProfile,
				SDKProfile: &config.SDKProfileCredentialProvider{Profile: "dev"},
			},
		},
	}
}

// sdkProfilePickerFixture builds a Component on the credentials table with an
// injected discovery seam, then opens the picker via 's' and delivers the
// loader result synchronously.
func sdkProfilePickerFixture(t *testing.T, cfg config.Config, profiles []awsclient.SDKProfile) (*Component, *fakeHost) {
	t.Helper()
	c, h := newContextsFixture(cfg, config.Creds{})
	c.Session.Loaders.SDKProfiles = func(context.Context) []awsclient.SDKProfile { return profiles }
	if cmd := c.OpenTable(h, TableCredentials); cmd != nil {
		t.Fatal("opening the credentials table should be synchronous")
	}
	if cmd := c.UpdateTable(h, keyRune('s')); cmd == nil {
		t.Fatal("'s' should start profile discovery")
	}
	if c.Table.Mode != TableModeSDKProfilePicker {
		t.Fatalf("mode = %v, want SDK profile picker", c.Table.Mode)
	}
	msg := LoadSDKProfilesCmd(c.Table.SDKProfileFlow.Gen, c.sdkProfileDiscoverer())()
	if cmd := c.UpdateTable(h, msg); cmd != nil {
		t.Fatal("loaded delivery should be synchronous")
	}
	return c, h
}

func TestLoadSDKProfilesCmd_DeliversItemsWithGen(t *testing.T) {
	discover := func(context.Context) []SDKProfileItem {
		return []SDKProfileItem{{Name: "dev", Kind: "static", Region: "us-east-1"}}
	}
	msg, ok := LoadSDKProfilesCmd(7, discover)().(SDKProfilesLoadedMsg)
	if !ok {
		t.Fatal("want SDKProfilesLoadedMsg")
	}
	if msg.Gen != 7 {
		t.Fatalf("gen = %d, want 7", msg.Gen)
	}
	if len(msg.Items) != 1 || msg.Items[0].Name != "dev" || msg.Items[0].Kind != "static" {
		t.Fatalf("items = %#v", msg.Items)
	}
}

func TestLoadSDKProfilesCmd_NilDiscovererYieldsEmpty(t *testing.T) {
	msg, ok := LoadSDKProfilesCmd(1, nil)().(SDKProfilesLoadedMsg)
	if !ok || msg.Gen != 1 || msg.Items != nil {
		t.Fatalf("msg = %#v, want empty gen-1 load", msg)
	}
}

func TestSDKProfilePickerPopulatesRowsWithAliasAndExists(t *testing.T) {
	c, _ := sdkProfilePickerFixture(t, sdkPickerConfig(), []awsclient.SDKProfile{
		{Name: "dev", Kind: "static", Region: "us-east-1"},
		{Name: "prod", Kind: "sso", Region: "us-west-2"},
	})
	rows := c.Table.SDKProfileFlow.Rows
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if !rows[0].Exists || rows[0].Alias != "dev" {
		t.Fatalf("dev row = %#v, want existing credential's alias", rows[0])
	}
	if rows[1].Exists || rows[1].Alias != "prod" {
		t.Fatalf("prod row = %#v, want fresh default alias", rows[1])
	}
	if c.Table.SDKProfileFlow.Load.Active() {
		t.Fatal("load should be finished after delivery")
	}
}

func TestSDKProfilePickerDefaultAliasDedupesAgainstExisting(t *testing.T) {
	cfg := sdkPickerConfig()
	// An unrelated credential already owns the alias "prod".
	cfg.Credentials = append(cfg.Credentials, config.Credential{
		ID:       "prod",
		Alias:    "prod",
		Provider: config.CredentialProviderSSORegistration,
		SSORegistration: &config.SSORegistrationCredentialProvider{
			StartURL: "https://example.awsapps.com/start",
			Region:   "us-east-1",
		},
	})
	c, _ := sdkProfilePickerFixture(t, cfg, []awsclient.SDKProfile{{Name: "prod"}})
	rows := c.Table.SDKProfileFlow.Rows
	if len(rows) != 1 || rows[0].Exists || rows[0].Alias != "prod-2" {
		t.Fatalf("rows = %#v, want deduped alias prod-2", rows)
	}
}

func TestSDKProfilePickerDropsStaleGeneration(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), nil)
	stale := SDKProfilesLoadedMsg{Gen: c.Table.SDKProfileFlow.Gen - 1, Items: []SDKProfileItem{{Name: "ghost"}}}
	_ = c.UpdateTable(h, stale)
	if len(c.Table.SDKProfileFlow.Rows) != 0 {
		t.Fatalf("stale load must be dropped, rows = %#v", c.Table.SDKProfileFlow.Rows)
	}
}

func TestSDKProfilePickerEnterCreatesCredentialAtCursor(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), []awsclient.SDKProfile{
		{Name: "prod", Kind: "sso", Region: "us-west-2"},
	})
	if cmd := c.UpdateTable(h, keyCode(tea.KeyEnter)); cmd != nil {
		t.Fatal("credential creation should complete synchronously")
	}
	if c.Table.Mode != TableModeTable || c.Table.Kind != TableCredentials {
		t.Fatalf("mode/kind = %v/%v, want credentials table", c.Table.Mode, c.Table.Kind)
	}
	if h.persisted != 1 {
		t.Fatalf("persisted = %d, want 1", h.persisted)
	}
	if !strings.Contains(h.status, "created 1 SDK profile credential") {
		t.Fatalf("status = %q", h.status)
	}
	if got := len(h.cfg.Credentials); got != 2 {
		t.Fatalf("credentials = %d, want 2", got)
	}
	created := h.cfg.Credentials[1]
	if created.Alias != "prod" || created.Provider != config.CredentialProviderSDKProfile ||
		created.SDKProfile == nil || created.SDKProfile.Profile != "prod" {
		t.Fatalf("created credential = %#v", created)
	}
}

func TestSDKProfilePickerMarkedRowsCreateBatch(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), []awsclient.SDKProfile{
		{Name: "alpha"},
		{Name: "beta"},
		{Name: "dev"}, // exists: not selectable, never recreated
	})
	_ = c.UpdateTable(h, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) // mark alpha
	c.Table.SDKProfileFlow.Tbl.SetCursor(1)
	_ = c.UpdateTable(h, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) // mark beta
	_ = c.UpdateTable(h, keyCode(tea.KeyEnter))
	if !strings.Contains(h.status, "created 2 SDK profile credential(s)") {
		t.Fatalf("status = %q", h.status)
	}
	if got := len(h.cfg.Credentials); got != 3 {
		t.Fatalf("credentials = %d, want 3", got)
	}
}

func TestSDKProfilePickerExistingRowDoesNotResubmit(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), []awsclient.SDKProfile{{Name: "dev"}})
	_ = c.UpdateTable(h, keyCode(tea.KeyEnter))
	if got := len(h.cfg.Credentials); got != 1 {
		t.Fatalf("credentials = %d, want unchanged", got)
	}
	if !strings.HasPrefix(h.status, "⚠") {
		t.Fatalf("status = %q, want warning", h.status)
	}
	if c.Table.Mode != TableModeSDKProfilePicker {
		t.Fatal("picker should stay open when nothing was created")
	}
}

func TestSDKProfilePickerManualEntryRoundTrip(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), nil)
	if cmd := c.UpdateTable(h, keyRune('m')); cmd == nil {
		t.Fatal("'m' should focus the manual form")
	}
	if c.Table.Mode != TableModeSDKPrompt || !c.Table.Forms.SDK.Focused(SDKAliasField) {
		t.Fatalf("mode = %v, want manual SDK prompt with alias focused", c.Table.Mode)
	}
	// Esc returns to the picker, not the base table (the picker is the entry
	// point for manual creation).
	_ = c.UpdateTable(h, keyCode(tea.KeyEscape))
	if c.Table.Mode != TableModeSDKProfilePicker {
		t.Fatalf("mode = %v, want SDK profile picker after esc", c.Table.Mode)
	}
}

func TestSDKProfilePickerEscCancelsToCredentialsTable(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), []awsclient.SDKProfile{{Name: "prod"}})
	_ = c.UpdateTable(h, keyCode(tea.KeyEscape))
	if c.Table.Mode != TableModeTable || c.Table.Kind != TableCredentials {
		t.Fatalf("mode/kind = %v/%v, want credentials table", c.Table.Mode, c.Table.Kind)
	}
	if !strings.Contains(h.status, "cancelled") {
		t.Fatalf("status = %q, want cancellation notice", h.status)
	}
}

func TestSDKProfilePickerFilterNarrowsRows(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), []awsclient.SDKProfile{
		{Name: "prod-admin"},
		{Name: "prod-readonly"},
		{Name: "staging"},
	})
	f := &c.Table.SDKProfileFlow
	if got := len(f.Tbl.Rows()); got != 3 {
		t.Fatalf("rows before filter = %d, want 3", got)
	}
	_ = c.UpdateTable(h, keyRune('/'))
	if !f.Filter.Active() {
		t.Fatal("filter should be active after '/'")
	}
	for _, ch := range "prod" {
		_ = c.UpdateTable(h, keyRune(ch))
	}
	if got := len(f.Tbl.Rows()); got != 2 {
		t.Fatalf("rows after filter = %d, want 2", got)
	}
	// The source-of-truth rows are untouched by the projection.
	if got := len(f.Rows); got != 3 {
		t.Fatalf("source rows = %d, want 3", got)
	}
}

func TestSDKProfilePickerReopenBumpsGeneration(t *testing.T) {
	c, h := sdkProfilePickerFixture(t, sdkPickerConfig(), nil)
	first := c.Table.SDKProfileFlow.Gen
	// Cancel back to the table, then reopen: the old in-flight generation
	// must never match the reopened picker.
	_ = c.UpdateTable(h, keyCode(tea.KeyEscape))
	_ = c.UpdateTable(h, keyRune('s'))
	if got := c.Table.SDKProfileFlow.Gen; got != first+1 {
		t.Fatalf("gen after reopen = %d, want %d", got, first+1)
	}
}
