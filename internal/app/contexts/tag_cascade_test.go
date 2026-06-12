package contexts

// Tag scopes cannot outlive their base: deleting the base region scope or
// the whole base group cascades to the tag scope (and its alias
// reservation), while a group that is merely pruned keeps its tag scopes.
// The post-delete config must validate cleanly — the scope index now treats
// a dangling tag-scope base as a hard issue, so a wrong cascade here would
// brick the config on the next load.

import (
	"testing"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// tagCascadeConfig decorates the delete fixture with one tag scope per
// cascade edge: based on a region scope, on a group, and on a group that is
// only ever pruned.
func tagCascadeConfig() config.Config {
	cfg := deleteTestConfig()
	cfg.TagScopes = []config.TagScope{
		{ID: "ts-on-scope", Alias: "tagged-role", BaseRegionScopeID: "rs-role-use1",
			Filters: []config.TagFilterEntry{{Key: "env", Values: []string{"prod"}}}},
		{ID: "ts-on-group", Alias: "tagged-all", BaseGroupScopeID: "g-all",
			Filters: []config.TagFilterEntry{{Key: "team"}}},
		{ID: "ts-on-pruned", Alias: "tagged-mixed", BaseGroupScopeID: "g-mixed",
			Filters: []config.TagFilterEntry{{Key: "owner"}}},
	}
	cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations,
		config.ScopeAliasReservation{Alias: "tagged-role", OwnerKind: config.AliasOwnerTagScope, OwnerID: "ts-on-scope"},
		config.ScopeAliasReservation{Alias: "tagged-all", OwnerKind: config.AliasOwnerTagScope, OwnerID: "ts-on-group"},
		config.ScopeAliasReservation{Alias: "tagged-mixed", OwnerKind: config.AliasOwnerTagScope, OwnerID: "ts-on-pruned"},
	)
	return cfg
}

func TestTagCascadeConfigIsValid(t *testing.T) {
	if issues := tagCascadeConfig().ValidateV3(nil); len(issues) > 0 {
		t.Fatalf("fixture config must validate cleanly, got %v", issues)
	}
}

// TestDeletePlanTagScopeCascadesWithRegionBase: deleting the SSO branch
// deletes rs-role-use1, so the tag scope based on it cascades; g-mixed is
// merely pruned, so its tag scope survives.
func TestDeletePlanTagScopeCascadesWithRegionBase(t *testing.T) {
	cfg := tagCascadeConfig()
	plan := newDeletePlan(TableCredentials)

	plan.addCredential(cfg, "sso-reg")
	plan.computeGroupMutations(cfg)
	plan.computeTagScopeCascade(cfg)

	if _, ok := plan.TagScopeIDs["ts-on-scope"]; !ok {
		t.Error("tag scope based on the deleted region scope should cascade")
	}
	for _, id := range []config.TagScopeID{"ts-on-group", "ts-on-pruned"} {
		if _, ok := plan.TagScopeIDs[id]; ok {
			t.Errorf("tag scope %q must survive (its base is not deleted)", id)
		}
	}
}

// TestDeletePlanTagScopeCascadesWithGroupBase: deleting the SDK branch
// empties and deletes g-all, cascading to its tag scope; the pruned g-mixed
// keeps its tag scope, and the region-scope-based tag scope is untouched.
func TestDeletePlanTagScopeCascadesWithGroupBase(t *testing.T) {
	cfg := tagCascadeConfig()
	plan := newDeletePlan(TableCredentials)

	plan.addCredential(cfg, "base")
	plan.computeGroupMutations(cfg)
	plan.computeTagScopeCascade(cfg)

	if _, ok := plan.TagScopeIDs["ts-on-group"]; !ok {
		t.Error("tag scope based on the deleted group should cascade")
	}
	for _, id := range []config.TagScopeID{"ts-on-scope", "ts-on-pruned"} {
		if _, ok := plan.TagScopeIDs[id]; ok {
			t.Errorf("tag scope %q must survive, got cascade %v", id, plan.TagScopeIDs)
		}
	}
}

// TestApplyContextDeletePlanPrunesTagScopes: applying the plan removes the
// cascaded tag scope and releases its alias reservation, and the post-delete
// config still validates (no dangling tag-scope base survives).
func TestApplyContextDeletePlanPrunesTagScopes(t *testing.T) {
	cfg := tagCascadeConfig()
	creds := deleteTestCreds()
	plan := newDeletePlan(TableCredentials)
	plan.addCredential(cfg, "sso-reg")
	plan.computeGroupMutations(cfg)
	plan.computeTagScopeCascade(cfg)

	applyContextDeletePlan(&cfg, &creds, plan)

	for _, ts := range cfg.TagScopes {
		if ts.ID == "ts-on-scope" {
			t.Error("cascaded tag scope should be removed from config")
		}
	}
	if len(cfg.TagScopes) != 2 {
		t.Errorf("tag scopes = %d, want the 2 survivors", len(cfg.TagScopes))
	}
	for _, r := range cfg.ScopeAliasReservations {
		if r.OwnerKind == config.AliasOwnerTagScope && r.OwnerID == "ts-on-scope" {
			t.Error("cascaded tag scope's alias reservation should be released")
		}
	}
	if issues := cfg.ValidateV3(nil); len(issues) > 0 {
		t.Errorf("post-delete config must stay valid, got %v", issues)
	}
}
