package contexts

// Package-boundary tests for the alias table edit/add/delete workflows.
// Covers: ValidateResourceTypeAlias rule enforcement, persistence round-trips
// through fakeHost, in-memory index consistency after each mutation, and the
// keypress routing that opens the correct mode.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// aliasTestConfig returns a minimal valid config with a couple of pre-existing
// resource-type aliases so we can assert collision detection.
func aliasTestConfig() config.Config {
	return config.Config{
		Version: config.CurrentConfigVersion,
		ResourceTypeAliases: map[string]string{
			"buckets": "AWS::S3::Bucket",
			"tables":  "AWS::DynamoDB::Table",
		},
	}
}

// reserved is the minimal builtinCommandAliases list used by tests.
var testReserved = []string{"credentials", "creds", "scope", "scopes", "aliases", "alias", "changes", "theme", "skin", "q!"}

// --- ValidateResourceTypeAlias -------------------------------------------------

func TestValidateResourceTypeAlias_EmptyAlias(t *testing.T) {
	cfg := aliasTestConfig()
	idx, issues := cfg.ScopeIndex(testReserved)
	if len(issues) > 0 {
		t.Fatalf("test config issues: %v", issues)
	}
	if got := ValidateResourceTypeAlias("", "AWS::S3::Bucket", "", testReserved, idx); got == "" {
		t.Error("want error for empty alias, got none")
	}
}

func TestValidateResourceTypeAlias_EmptyType(t *testing.T) {
	cfg := aliasTestConfig()
	idx, issues := cfg.ScopeIndex(testReserved)
	if len(issues) > 0 {
		t.Fatalf("test config issues: %v", issues)
	}
	if got := ValidateResourceTypeAlias("vpcs", "", "", testReserved, idx); got == "" {
		t.Error("want error for empty type, got none")
	}
}

func TestValidateResourceTypeAlias_ReservedBuiltin(t *testing.T) {
	cfg := aliasTestConfig()
	idx, issues := cfg.ScopeIndex(testReserved)
	if len(issues) > 0 {
		t.Fatalf("test config issues: %v", issues)
	}
	for _, reserved := range []string{"alias", "aliases", "creds", "scope"} {
		if got := ValidateResourceTypeAlias(reserved, "AWS::S3::Bucket", "", testReserved, idx); got == "" {
			t.Errorf("want error for reserved builtin %q, got none", reserved)
		}
	}
}

func TestValidateResourceTypeAlias_DuplicateAlias(t *testing.T) {
	cfg := aliasTestConfig()
	idx, issues := cfg.ScopeIndex(testReserved)
	if len(issues) > 0 {
		t.Fatalf("test config issues: %v", issues)
	}
	// "buckets" already exists
	if got := ValidateResourceTypeAlias("buckets", "AWS::EC2::VPC", "", testReserved, idx); got == "" {
		t.Error("want error for duplicate alias, got none")
	}
}

func TestValidateResourceTypeAlias_SameOwnerIsNotDuplicate(t *testing.T) {
	// Editing an alias to the same token should pass uniqueness.
	cfg := aliasTestConfig()
	idx, issues := cfg.ScopeIndex(testReserved)
	if len(issues) > 0 {
		t.Fatalf("test config issues: %v", issues)
	}
	if got := ValidateResourceTypeAlias("buckets", "AWS::S3::Bucket", "buckets", testReserved, idx); got != "" {
		t.Errorf("want no error for unchanged owner alias, got: %s", got)
	}
}

func TestValidateResourceTypeAlias_NewValidAlias(t *testing.T) {
	cfg := aliasTestConfig()
	idx, issues := cfg.ScopeIndex(testReserved)
	if len(issues) > 0 {
		t.Fatalf("test config issues: %v", issues)
	}
	if got := ValidateResourceTypeAlias("vpcs", "AWS::EC2::VPC", "", testReserved, idx); got != "" {
		t.Errorf("want no error for valid new alias, got: %s", got)
	}
}

// --- Add alias round-trip -------------------------------------------------------

func TestAliasAdd_PersistsAndUpdatesIndex(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)

	// Simulate the '+' keypress to open the add prompt.
	cmd := c.openAliasAddPrompt(h)
	if cmd != nil {
		cmd()
	}
	if c.Table.Mode != TableModeAliasEditPrompt {
		t.Fatalf("expected AliasEditPrompt mode, got %v", c.Table.Mode)
	}
	if c.Table.AliasEdit != "" {
		t.Errorf("new-alias prompt must have empty AliasEdit, got %q", c.Table.AliasEdit)
	}

	// Fill in valid values and submit.
	c.Table.Forms.Alias.SetValue(AliasTokenField, "vpcs")
	c.Table.Forms.Alias.SetValue(AliasTypeField, "AWS::EC2::VPC")
	submitCmd := c.submitAliasEdit(h)
	if submitCmd != nil {
		submitCmd()
	}
	if c.Table.Mode != TableModeTable {
		t.Errorf("expected table mode after submit, got %v", c.Table.Mode)
	}
	if h.persisted == 0 {
		t.Error("expected PersistConfig to be called")
	}
	// Index must contain the new alias.
	if typeName, ok := c.Index.ResourceTypeAliases["vpcs"]; !ok || typeName != "AWS::EC2::VPC" {
		t.Errorf("index missing vpcs alias: ok=%v typeName=%q", ok, typeName)
	}
	// Config map must contain it too.
	if typeName := h.cfg.ResourceTypeAliases["vpcs"]; typeName != "AWS::EC2::VPC" {
		t.Errorf("config missing vpcs alias: %q", typeName)
	}
}

func TestAliasAdd_RejectsBuiltinConflict(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	// Give the component the reserved list so ValidateResourceTypeAlias sees it.
	c.Session.ReservedAliases = testReserved
	_ = c.open(h, TableAliases)
	c.openAliasAddPrompt(h)

	c.Table.Forms.Alias.SetValue(AliasTokenField, "alias")
	c.Table.Forms.Alias.SetValue(AliasTypeField, "AWS::S3::Bucket")
	c.submitAliasEdit(h)

	if c.Table.Mode != TableModeAliasEditPrompt {
		t.Error("expected to stay in edit mode on validation failure")
	}
	if h.persisted > 0 {
		t.Error("PersistConfig must not be called on validation failure")
	}
}

func TestAliasAdd_RejectsDuplicateAlias(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)
	c.openAliasAddPrompt(h)

	c.Table.Forms.Alias.SetValue(AliasTokenField, "buckets") // already exists
	c.Table.Forms.Alias.SetValue(AliasTypeField, "AWS::EC2::VPC")
	c.submitAliasEdit(h)

	if c.Table.Mode != TableModeAliasEditPrompt {
		t.Error("expected to stay in edit mode on duplicate alias")
	}
	if h.persisted > 0 {
		t.Error("PersistConfig must not be called on duplicate alias")
	}
}

// --- Edit alias round-trip ------------------------------------------------------

func TestAliasEdit_RenameAliasToken(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)

	// Position cursor on first alias row — open edit.
	c.Table.Tbl.SetCursor(0)
	cmd := c.openAliasEditPrompt(h)
	if cmd != nil {
		cmd()
	}
	if c.Table.Mode != TableModeAliasEditPrompt {
		t.Fatalf("expected AliasEditPrompt mode, got %v", c.Table.Mode)
	}
	ownerAlias := c.Table.AliasEdit
	if ownerAlias == "" {
		t.Fatal("AliasEdit must be set on edit open")
	}

	// Rename to "s3-buckets" keeping the same type.
	c.Table.Forms.Alias.SetValue(AliasTokenField, "s3-buckets")
	c.Table.Forms.Alias.SetValue(AliasTypeField, c.Table.Forms.Alias.Value(AliasTypeField))
	c.submitAliasEdit(h)

	if h.persisted == 0 {
		t.Error("expected PersistConfig to be called")
	}
	// Old alias must be gone.
	if _, ok := c.Index.ResourceTypeAliases[ownerAlias]; ok {
		t.Errorf("old alias %q still in index after rename", ownerAlias)
	}
	// New alias must be present.
	if _, ok := c.Index.ResourceTypeAliases["s3-buckets"]; !ok {
		t.Error("new alias s3-buckets not found in index after rename")
	}
}

func TestAliasEdit_ChangeTargetType(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)

	c.Table.Tbl.SetCursor(0)
	cmd := c.openAliasEditPrompt(h)
	if cmd != nil {
		cmd()
	}

	origAlias := c.Table.AliasEdit
	// Keep alias token, change type.
	c.Table.Forms.Alias.SetValue(AliasTokenField, origAlias)
	c.Table.Forms.Alias.SetValue(AliasTypeField, "AWS::EC2::VPC")
	c.submitAliasEdit(h)

	if typeName := c.Index.ResourceTypeAliases[origAlias]; typeName != "AWS::EC2::VPC" {
		t.Errorf("type not updated: got %q, want AWS::EC2::VPC", typeName)
	}
}

// --- Delete alias round-trip ----------------------------------------------------

func TestAliasDelete_RemovesFromIndexAndConfig(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)

	c.Table.Tbl.SetCursor(0)
	firstAlias := aliasAtRow(c.Table.BaseRows, 0)
	if firstAlias == "" {
		t.Fatal("test requires at least one alias row")
	}

	openCmd := c.openAliasDeleteConfirm(h)
	if openCmd != nil {
		openCmd()
	}
	if c.Table.Mode != TableModeAliasDeleteConfirm {
		t.Fatalf("expected AliasDeleteConfirm mode, got %v", c.Table.Mode)
	}
	if c.Table.AliasEdit != firstAlias {
		t.Errorf("AliasEdit = %q, want %q", c.Table.AliasEdit, firstAlias)
	}

	// Confirm the delete.
	c.submitAliasDelete(h)

	if h.persisted == 0 {
		t.Error("expected PersistConfig to be called")
	}
	if _, ok := c.Index.ResourceTypeAliases[firstAlias]; ok {
		t.Errorf("alias %q still in index after delete", firstAlias)
	}
	if _, ok := h.cfg.ResourceTypeAliases[firstAlias]; ok {
		t.Errorf("alias %q still in config after delete", firstAlias)
	}
}

func TestAliasDelete_CancelRestoresMode(t *testing.T) {
	cfg := aliasTestConfig()
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)

	c.Table.Tbl.SetCursor(0)
	c.openAliasDeleteConfirm(h)

	// Send esc.
	c.updateAliasDeleteConfirm(h, tea.KeyPressMsg{Code: tea.KeyEsc})

	if c.Table.Mode != TableModeTable {
		t.Errorf("expected table mode after cancel, got %v", c.Table.Mode)
	}
	if h.persisted > 0 {
		t.Error("PersistConfig must not be called on cancel")
	}
}

// --- Mode registry completeness --------------------------------------------------

func TestAliasModesRegistered(t *testing.T) {
	for _, mode := range []TableMode{TableModeAliasEditPrompt, TableModeAliasDeleteConfirm} {
		if _, ok := RegisteredMode(mode); !ok {
			t.Errorf("mode %v not registered in modeRegistry", mode)
		}
	}
}

// --- Row structure ---------------------------------------------------------------

// TestAliasRowsOnePerAlias guards that the table produces one row per alias
// token (not one per type), enabling individual per-alias operations.
func TestAliasRowsOnePerAlias(t *testing.T) {
	cfg := config.Config{
		Version: config.CurrentConfigVersion,
		ResourceTypeAliases: map[string]string{
			"buckets":  "AWS::S3::Bucket",
			"s3":      "AWS::S3::Bucket",
			"tables":  "AWS::DynamoDB::Table",
		},
	}
	c, h := newContextsFixture(cfg, config.Creds{})
	_ = c.open(h, TableAliases)
	if len(c.Table.BaseRows) != 3 {
		t.Errorf("want 3 rows (one per alias), got %d", len(c.Table.BaseRows))
	}
	// Each row's first column is the alias token.
	seen := map[string]bool{}
	for _, row := range c.Table.BaseRows {
		seen[row[0]] = true
	}
	for _, alias := range []string{"buckets", "s3", "tables"} {
		if !seen[alias] {
			t.Errorf("alias %q not found in rows", alias)
		}
	}
}
