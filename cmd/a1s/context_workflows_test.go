package main

import (
	"reflect"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// TestApplyConfigMutationRestoresSnapshotOnValidationFailure pins the helper's
// contract: a mutation that fails scope-index validation must leave m.cfg
// byte-identical to the pre-mutation state (no half-applied edit survives to
// be persisted by a later flow — the bug the hand-rolled rollbacks, and one
// missing rollback, used to risk).
func TestApplyConfigMutationRestoresSnapshotOnValidationFailure(t *testing.T) {
	m := withSession(newTestModel(t))
	m.cfg.Credentials = []config.Credential{{ID: "sdk", Alias: "sdk", Provider: config.CredentialProviderSDKProfile}}
	m.cfg.RegionScopes = []config.RegionScope{{ID: "east", Alias: "east", CredentialID: "sdk", Region: "us-east-1"}}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("setup config should be valid, got issues: %v", issues)
	}
	before, err := m.cfg.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	indexBefore := m.contexts.Index

	issues := m.applyConfigMutation(func(cfg *config.Config) {
		// A second region scope reusing an existing alias is invalid: the
		// shared alias namespace is first-come-first-served.
		cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
			ID: "east-2", Alias: "east", CredentialID: "sdk", Region: "us-east-2",
		})
	})

	if len(issues) == 0 {
		t.Fatal("expected validation issues for a duplicate scope alias")
	}
	if !reflect.DeepEqual(m.cfg, before) {
		t.Fatalf("failed mutation left config modified:\n got %+v\nwant %+v", m.cfg, before)
	}
	if !reflect.DeepEqual(m.contexts.Index, indexBefore) {
		t.Fatal("failed mutation modified the scope index")
	}
}

// TestApplyConfigMutationKeepsValidMutation pins the success path: the
// mutation survives, and the scope index re-derives from it.
func TestApplyConfigMutationKeepsValidMutation(t *testing.T) {
	m := withSession(newTestModel(t))
	m.cfg.Credentials = []config.Credential{{ID: "sdk", Alias: "sdk", Provider: config.CredentialProviderSDKProfile}}
	if issues := m.refreshContextRuntimeFromConfig(); len(issues) > 0 {
		t.Fatalf("setup config should be valid, got issues: %v", issues)
	}

	issues := m.applyConfigMutation(func(cfg *config.Config) {
		cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
			ID: "west", Alias: "west", CredentialID: "sdk", Region: "us-west-2",
		})
	})

	if len(issues) > 0 {
		t.Fatalf("valid mutation reported issues: %v", issues)
	}
	if len(m.cfg.RegionScopes) != 1 || m.cfg.RegionScopes[0].Alias != "west" {
		t.Fatalf("mutation not applied: %+v", m.cfg.RegionScopes)
	}
	if _, ok := m.contexts.Index.ScopeByAlias("west"); !ok {
		t.Fatal("scope index was not re-derived from the mutated config")
	}
}
