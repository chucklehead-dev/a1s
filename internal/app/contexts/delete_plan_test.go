package contexts

// Package-boundary tests for the destructive delete cascade: the plan's
// dependency closure (SSO registration → role children, assume-role chains,
// credential → region scopes → emptied groups), the config application with
// its active-scope and alias-reservation pruning, and the prompt workflow
// through the fakeHost. This is the riskiest pure logic in the cluster — a
// wrong cascade silently deletes the wrong configuration.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// deleteTestConfig builds a valid v3 config exercising every cascade edge:
// an SSO registration with a role child, a three-hop assume-role chain off
// an SDK profile, region scopes on both branches, and two groups — one fully
// covered by the SDK branch, one mixing both branches.
func deleteTestConfig() config.Config {
	return config.Config{
		Version: config.CurrentConfigVersion,
		Credentials: []config.Credential{
			{ID: "sso-reg", Alias: "org", Provider: config.CredentialProviderSSORegistration,
				SSORegistration: &config.SSORegistrationCredentialProvider{StartURL: "https://example.awsapps.com/start", Region: "us-east-1"}},
			{ID: "sso-role", Alias: "dev-role", Provider: config.CredentialProviderSSORole,
				SSORole: &config.SSORoleCredentialProvider{RegistrationCredentialID: "sso-reg", AccountID: "111111111111", RoleName: "Dev"}},
			{ID: "base", Alias: "base", Provider: config.CredentialProviderSDKProfile,
				SDKProfile: &config.SDKProfileCredentialProvider{Profile: "default"}},
			{ID: "hop1", Alias: "hop1", Provider: config.CredentialProviderAssumeRole,
				AssumeRole: &config.AssumeRoleCredentialProvider{SourceCredentialID: "base", RoleARN: "arn:aws:iam::111111111111:role/Hop1"}},
			{ID: "hop2", Alias: "hop2", Provider: config.CredentialProviderAssumeRole,
				AssumeRole: &config.AssumeRoleCredentialProvider{SourceCredentialID: "hop1", RoleARN: "arn:aws:iam::111111111111:role/Hop2"}},
		},
		RegionScopes: []config.RegionScope{
			{ID: "rs-role-use1", Alias: "role-use1", CredentialID: "sso-role", Region: "us-east-1"},
			{ID: "rs-base-use1", Alias: "base-use1", CredentialID: "base", Region: "us-east-1"},
			{ID: "rs-base-usw2", Alias: "base-usw2", CredentialID: "base", Region: "us-west-2"},
		},
		GroupScopes: []config.GroupScope{
			{ID: "g-all", Alias: "all", RegionScopeIDs: []config.RegionScopeID{"rs-base-use1", "rs-base-usw2"}},
			{ID: "g-mixed", Alias: "mixed", RegionScopeIDs: []config.RegionScopeID{"rs-role-use1", "rs-base-use1"}},
		},
		ScopeAliasReservations: []config.ScopeAliasReservation{
			{Alias: "role-use1", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "rs-role-use1"},
			{Alias: "base-use1", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "rs-base-use1"},
			{Alias: "base-usw2", OwnerKind: config.AliasOwnerRegionScope, OwnerID: "rs-base-usw2"},
			{Alias: "all", OwnerKind: config.AliasOwnerGroupScope, OwnerID: "g-all"},
			{Alias: "mixed", OwnerKind: config.AliasOwnerGroupScope, OwnerID: "g-mixed"},
		},
	}
}

func deleteTestCreds() config.Creds {
	return config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{
		"sso-reg": {ClientID: "cid", ClientSecret: "secret"},
	}}
}

func TestDeleteTestConfigIsValid(t *testing.T) {
	if issues := deleteTestConfig().ValidateV3(nil); len(issues) > 0 {
		t.Fatalf("fixture config must validate cleanly, got %v", issues)
	}
}

func TestDeletePlanSSORegistrationCascades(t *testing.T) {
	cfg := deleteTestConfig()
	plan := newDeletePlan(TableCredentials)

	plan.addCredential(cfg, "sso-reg")
	plan.computeGroupMutations(cfg)

	for _, id := range []config.CredentialID{"sso-reg", "sso-role"} {
		if _, ok := plan.CredentialIDs[id]; !ok {
			t.Errorf("cascade should delete credential %q", id)
		}
	}
	for _, id := range []config.CredentialID{"base", "hop1", "hop2"} {
		if _, ok := plan.CredentialIDs[id]; ok {
			t.Errorf("cascade must not touch unrelated credential %q", id)
		}
	}
	if _, ok := plan.ResourceIDs["rs-role-use1"]; !ok {
		t.Error("cascade should delete the role-backed region scope")
	}
	if len(plan.GroupIDs) != 0 {
		t.Errorf("no group is fully emptied, got %v", plan.GroupIDs)
	}
	if members, ok := plan.ModifiedGroups["g-mixed"]; !ok || len(members) != 1 || members[0] != "rs-base-use1" {
		t.Errorf("g-mixed should shrink to its surviving member, got %v", plan.ModifiedGroups)
	}
}

func TestDeletePlanAssumeRoleChainCascades(t *testing.T) {
	cfg := deleteTestConfig()
	plan := newDeletePlan(TableCredentials)

	plan.addCredential(cfg, "base")
	plan.computeGroupMutations(cfg)

	for _, id := range []config.CredentialID{"base", "hop1", "hop2"} {
		if _, ok := plan.CredentialIDs[id]; !ok {
			t.Errorf("assume-role chain should cascade to %q", id)
		}
	}
	for _, id := range []config.RegionScopeID{"rs-base-use1", "rs-base-usw2"} {
		if _, ok := plan.ResourceIDs[id]; !ok {
			t.Errorf("scopes on the deleted credential should delete, missing %q", id)
		}
	}
	if _, ok := plan.GroupIDs["g-all"]; !ok {
		t.Error("a group whose members all delete should delete too")
	}
	if members, ok := plan.ModifiedGroups["g-mixed"]; !ok || len(members) != 1 || members[0] != "rs-role-use1" {
		t.Errorf("g-mixed should keep its role-backed member, got %v", plan.ModifiedGroups)
	}
}

func TestApplyContextDeletePlanClearsActiveAndPrunes(t *testing.T) {
	cfg := deleteTestConfig()
	cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindRegion, ID: "rs-role-use1", ResourceType: "AWS::S3::Bucket"}
	creds := deleteTestCreds()
	plan := newDeletePlan(TableCredentials)
	plan.addCredential(cfg, "sso-reg")
	plan.computeGroupMutations(cfg)

	removedActive, modifiedActiveGroup := applyContextDeletePlan(&cfg, &creds, plan)

	if !removedActive || modifiedActiveGroup {
		t.Errorf("flags = (%v, %v), want active region scope removed", removedActive, modifiedActiveGroup)
	}
	if cfg.ActiveScope != (config.ActiveScope{}) {
		t.Errorf("active scope should clear, got %+v", cfg.ActiveScope)
	}
	if len(cfg.Credentials) != 3 {
		t.Errorf("credentials = %d, want the 3 SDK-branch survivors", len(cfg.Credentials))
	}
	for _, r := range cfg.ScopeAliasReservations {
		if r.OwnerID == "rs-role-use1" {
			t.Error("deleted scope's alias reservation should be released")
		}
	}
	if _, ok := creds.SSORegistrations["sso-reg"]; ok {
		t.Error("sensitive SSO material for the deleted registration should be pruned")
	}
	if issues := cfg.ValidateV3(nil); len(issues) > 0 {
		t.Errorf("post-delete config must stay valid, got %v", issues)
	}
}

func TestApplyContextDeletePlanFlagsModifiedActiveGroup(t *testing.T) {
	cfg := deleteTestConfig()
	cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindGroup, ID: "g-mixed", ResourceType: "AWS::S3::Bucket"}
	creds := config.Creds{}
	plan := newDeletePlan(TableResources)
	plan.addResource(cfg, "rs-base-use1")
	plan.computeGroupMutations(cfg)

	removedActive, modifiedActiveGroup := applyContextDeletePlan(&cfg, &creds, plan)

	if removedActive || !modifiedActiveGroup {
		t.Errorf("flags = (%v, %v), want modified active group", removedActive, modifiedActiveGroup)
	}
	for _, group := range cfg.GroupScopes {
		if group.ID == "g-mixed" {
			if len(group.RegionScopeIDs) != 1 || group.RegionScopeIDs[0] != "rs-role-use1" {
				t.Errorf("g-mixed members = %v, want the surviving member only", group.RegionScopeIDs)
			}
		}
		if group.ID == "g-all" {
			if len(group.RegionScopeIDs) != 1 || group.RegionScopeIDs[0] != "rs-base-usw2" {
				t.Errorf("g-all members = %v, want rs-base-usw2 only", group.RegionScopeIDs)
			}
		}
	}
}

func TestOpenDeletePromptRequiresSelection(t *testing.T) {
	c, h := newContextsFixture(config.Config{Version: config.CurrentConfigVersion}, config.Creds{})
	c.Table.Kind = TableCredentials

	_ = c.openDeletePrompt(h)

	if c.Table.Mode == TableModeDeletePrompt {
		t.Error("empty selection must not open the delete prompt")
	}
	if !strings.Contains(h.status, "no credential or scope selected") {
		t.Errorf("status = %q, want empty-selection notice", h.status)
	}
}

func TestDeletePromptPreviewListsCascade(t *testing.T) {
	c, h := newContextsFixture(deleteTestConfig(), deleteTestCreds())
	c.Table.Kind = TableCredentials // cursor 0 = sso-reg

	_ = c.openDeletePrompt(h)

	if c.Table.Mode != TableModeDeletePrompt {
		t.Fatal("delete prompt should open")
	}
	preview := strings.Join(c.Table.DeletePlan.Lines, "\n")
	for _, want := range []string{
		"Credential: org",
		"Credential: dev-role",
		"Region scope: role-use1",
		"Update group: mixed (1 member(s) remain)",
	} {
		if !strings.Contains(preview, want) {
			t.Errorf("preview missing %q:\n%s", want, preview)
		}
	}
}

func TestDeletePromptEscCancels(t *testing.T) {
	c, h := newContextsFixture(deleteTestConfig(), deleteTestCreds())
	c.Table.Kind = TableCredentials
	_ = c.openDeletePrompt(h)

	_ = c.updateDeletePrompt(h, tea.KeyPressMsg{Code: tea.KeyEscape})

	if c.Table.Mode != TableModeTable || !c.Table.DeletePlan.empty() {
		t.Error("esc should cancel and clear the plan")
	}
	if len(h.cfg.Credentials) != 5 {
		t.Error("cancel must not touch the config")
	}
	if !strings.Contains(h.status, "deletion cancelled") {
		t.Errorf("status = %q, want cancellation notice", h.status)
	}
}

func TestSubmitContextDeleteAppliesCascade(t *testing.T) {
	c, h := newContextsFixture(deleteTestConfig(), deleteTestCreds())
	c.Table.Kind = TableCredentials // cursor 0 = sso-reg
	_ = c.openDeletePrompt(h)

	_ = c.updateDeletePrompt(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	if len(h.cfg.Credentials) != 3 {
		t.Fatalf("credentials = %d, want 3 after the SSO branch deletes", len(h.cfg.Credentials))
	}
	if len(h.cfg.RegionScopes) != 2 {
		t.Errorf("region scopes = %d, want the 2 SDK-branch scopes", len(h.cfg.RegionScopes))
	}
	if h.persisted != 1 {
		t.Errorf("persisted = %d, want exactly one config persist", h.persisted)
	}
	if len(h.savedCreds) != 1 {
		t.Fatalf("saved creds %d times, want 1 (an SSO registration was deleted)", len(h.savedCreds))
	}
	if _, ok := h.savedCreds[0].SSORegistrations["sso-reg"]; ok {
		t.Error("saved credentials should no longer carry the deleted registration")
	}
	if len(h.finishCalls) != 1 {
		t.Errorf("FinishScopeDelete calls = %d, want 1", len(h.finishCalls))
	}
	if c.Table.Mode != TableModeTable {
		t.Error("table should return to base mode after the delete")
	}
	if !strings.Contains(h.status, "deleted credential/scope configuration") {
		t.Errorf("status = %q, want deletion summary", h.status)
	}
	if issues := h.cfg.ValidateV3(nil); len(issues) > 0 {
		t.Errorf("post-delete config must stay valid, got %v", issues)
	}
}

func TestSubmitContextDeleteSkipsCredsSaveWithoutSSODeletes(t *testing.T) {
	cfg := deleteTestConfig()
	c, h := newContextsFixture(cfg, deleteTestCreds())
	c.Table.Kind = TableResources
	// Plan a pure region-scope delete: no SSO registration involved.
	plan := newDeletePlan(TableResources)
	plan.addResource(cfg, "rs-base-usw2")
	plan.computeGroupMutations(cfg)
	plan.finish(c, h)
	c.Table.Mode = TableModeDeletePrompt
	c.Table.DeletePlan = plan

	_ = c.updateDeletePrompt(h, tea.KeyPressMsg{Code: tea.KeyEnter})

	if len(h.savedCreds) != 0 {
		t.Errorf("creds saved %d times, want 0 (no SSO registration deleted)", len(h.savedCreds))
	}
	if len(h.cfg.RegionScopes) != 2 {
		t.Errorf("region scopes = %d, want 2 survivors", len(h.cfg.RegionScopes))
	}
	if h.persisted != 1 {
		t.Errorf("persisted = %d, want 1", h.persisted)
	}
}
