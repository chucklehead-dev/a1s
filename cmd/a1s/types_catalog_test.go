package main

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// TestSelectTypeWithScopeActiveOpensResourceList covers the types-table enter
// outcome when a scope is already active: the type becomes active and the
// resource list opens, exactly like the resource-type picker's confirm.
func TestSelectTypeWithScopeActiveOpensResourceList(t *testing.T) {
	m := withSession(newTestModel(t))
	m.state = screenContextTable

	cmd := m.SelectType("AWS::S3::Bucket")
	if cmd == nil {
		t.Fatal("SelectType with active scope should return a load command")
	}
	if m.state != screenResourceList {
		t.Fatalf("state = %v, want resource list", m.state)
	}
	if m.aws == nil || m.aws.typeName != "AWS::S3::Bucket" {
		t.Fatalf("active type = %#v, want AWS::S3::Bucket", m.aws)
	}
}

// TestSelectTypeWithNoScopeOpensScopeTable covers the other outcome: with no
// scope active the scope table opens and the chosen type is remembered so the
// scope picked there activates on it.
func TestSelectTypeWithNoScopeOpensScopeTable(t *testing.T) {
	m := commandPaletteTargetModel(t)
	m = step(m, tea.WindowSizeMsg{Width: termWidth, Height: termHeight})
	m.state = screenResourceType
	m.aws = nil
	m.activeTarget = config.ScopeRef{}
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""

	cmd := m.SelectType("AWS::S3::Bucket")
	_ = cmd
	if m.state != screenContextTable {
		t.Fatalf("state = %v, want context table", m.state)
	}
	if m.contexts.Table.Kind != contexts.TableResources {
		t.Fatalf("table kind = %v, want scope (resources) table", m.contexts.Table.Kind)
	}
	if m.cfg.ActiveScope.ResourceType != "AWS::S3::Bucket" {
		t.Fatalf("remembered type = %q, want AWS::S3::Bucket", m.cfg.ActiveScope.ResourceType)
	}
}

// TestTypeCatalogDerivesFaintFromScopeCache verifies the catalogue marks a type
// enabled nowhere in the active scope as not-enabled (the Faint signal), and
// keeps ScopeActive false when no scope is active.
func TestTypeCatalogDerivesEnabledFromScopeCache(t *testing.T) {
	m := withSession(newTestModel(t))
	// Seed the global catalogue and the per-scope enabled set (the in-memory
	// typeCache, the freshest source) so no AWS call is needed.
	m.typeCache[m.browseScopeKey()] = []list.Item{
		resourceTypeItem{typeName: "AWS::S3::Bucket"},
	}
	rows := m.typeCatalogFromNames([]string{"AWS::S3::Bucket", "AWS::SQS::Queue"})

	byName := map[string]contexts.TypeRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	if !byName["AWS::S3::Bucket"].ScopeActive {
		t.Error("active scope should set ScopeActive")
	}
	if !byName["AWS::S3::Bucket"].EnabledInScope {
		t.Error("S3 is in the per-scope cache; should be enabled")
	}
	if byName["AWS::SQS::Queue"].EnabledInScope {
		t.Error("SQS is not in the per-scope cache; should be not-enabled (faint)")
	}
}

// TestTypeCatalogNoScopeNeverFaint confirms nothing is faint with no scope.
func TestTypeCatalogNoScopeNeverFaint(t *testing.T) {
	m := newTestModel(t)
	m.aws = nil
	m.activeRegionScope = nil
	m.activeGroupScopeID = ""
	m.activeTarget = config.ScopeRef{}
	rows := m.typeCatalogFromNames([]string{"AWS::S3::Bucket"})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].ScopeActive {
		t.Error("no scope active should leave ScopeActive false (nothing faint)")
	}
}
