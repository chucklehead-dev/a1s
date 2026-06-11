package contexts

// Spec-propagated property (specs/a1s.allium): the delete cascade must
// preserve every config invariant for ARBITRARY valid configurations —
// CredentialAliasesAreUnique, RegionScopeAliasesAreReserved,
// GroupScopeAliasesAreReserved, GroupScopesHaveMembers,
// AssumedRoleChainsAreAcyclic, and ActiveTargetIsSingular all reduce to
// post-delete checks here. The example tests in delete_plan_test.go pin one
// fixture; this generates the config, the delete seed, and checks closure.

import (
	"fmt"
	"testing"

	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/config"
)

// drawDeleteWorld builds a random VALID config: a base layer of SDK/SSO
// registration credentials, optional SSO roles and assume-role chains
// referencing earlier credentials (acyclic by construction), region scopes
// with reserved aliases, and groups over non-empty scope subsets.
func drawDeleteWorld(ht *hegel.T) (config.Config, config.Creds) {
	cfg := config.Config{Version: config.CurrentConfigVersion}
	creds := config.Creds{SSORegistrations: map[config.CredentialID]config.SSOCreds{}}

	base := hegel.Draw(ht, hegel.Integers(1, 3))
	for i := 0; i < base; i++ {
		id := config.CredentialID(fmt.Sprintf("cred-%d", i))
		if hegel.Draw(ht, hegel.Booleans()) {
			cfg.Credentials = append(cfg.Credentials, config.Credential{
				ID: id, Alias: string(id), Provider: config.CredentialProviderSDKProfile,
				SDKProfile: &config.SDKProfileCredentialProvider{Profile: "p"},
			})
		} else {
			cfg.Credentials = append(cfg.Credentials, config.Credential{
				ID: id, Alias: string(id), Provider: config.CredentialProviderSSORegistration,
				SSORegistration: &config.SSORegistrationCredentialProvider{StartURL: "https://x.awsapps.com/start", Region: "us-east-1"},
			})
			creds.SSORegistrations[id] = config.SSOCreds{ClientID: "c", ClientSecret: "s"}
		}
	}
	// SSO roles hang off registrations; assume-role hops chain off any
	// EARLIER credential (index order guarantees acyclicity).
	extra := hegel.Draw(ht, hegel.Integers(0, 3))
	for i := 0; i < extra; i++ {
		id := config.CredentialID(fmt.Sprintf("extra-%d", i))
		parent := cfg.Credentials[hegel.Draw(ht, hegel.Integers(0, len(cfg.Credentials)-1))]
		if parent.Provider == config.CredentialProviderSSORegistration {
			cfg.Credentials = append(cfg.Credentials, config.Credential{
				ID: id, Alias: string(id), Provider: config.CredentialProviderSSORole,
				SSORole: &config.SSORoleCredentialProvider{RegistrationCredentialID: parent.ID, AccountID: "111111111111", RoleName: "R"},
			})
		} else {
			cfg.Credentials = append(cfg.Credentials, config.Credential{
				ID: id, Alias: string(id), Provider: config.CredentialProviderAssumeRole,
				AssumeRole: &config.AssumeRoleCredentialProvider{SourceCredentialID: parent.ID, RoleARN: "arn:aws:iam::111111111111:role/R"},
			})
		}
	}

	// Region scopes over AWS-resolving credentials (not registrations).
	resolving := make([]config.CredentialID, 0, len(cfg.Credentials))
	for _, c := range cfg.Credentials {
		if c.Provider != config.CredentialProviderSSORegistration {
			resolving = append(resolving, c.ID)
		}
	}
	scopes := 0
	if len(resolving) > 0 {
		scopes = hegel.Draw(ht, hegel.Integers(1, 4))
	}
	for i := 0; i < scopes; i++ {
		id := config.RegionScopeID(fmt.Sprintf("rs-%d", i))
		cfg.RegionScopes = append(cfg.RegionScopes, config.RegionScope{
			ID: id, Alias: string(id),
			CredentialID: resolving[hegel.Draw(ht, hegel.Integers(0, len(resolving)-1))],
			Region:       "us-east-1",
		})
		cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
			Alias: string(id), OwnerKind: config.AliasOwnerRegionScope, OwnerID: string(id),
		})
	}
	groups := 0
	if scopes > 0 {
		groups = hegel.Draw(ht, hegel.Integers(0, 2))
	}
	for i := 0; i < groups; i++ {
		id := config.GroupScopeID(fmt.Sprintf("g-%d", i))
		members := make([]config.RegionScopeID, 0, scopes)
		for _, rs := range cfg.RegionScopes {
			if hegel.Draw(ht, hegel.Booleans()) {
				members = append(members, rs.ID)
			}
		}
		if len(members) == 0 {
			members = append(members, cfg.RegionScopes[0].ID)
		}
		cfg.GroupScopes = append(cfg.GroupScopes, config.GroupScope{ID: id, Alias: string(id), RegionScopeIDs: members})
		cfg.ScopeAliasReservations = append(cfg.ScopeAliasReservations, config.ScopeAliasReservation{
			Alias: string(id), OwnerKind: config.AliasOwnerGroupScope, OwnerID: string(id),
		})
	}
	// Random resumable target (ActiveTargetIsSingular is structural; the
	// property checks the cascade clears it iff its target dies).
	if scopes > 0 && hegel.Draw(ht, hegel.Booleans()) {
		if groups > 0 && hegel.Draw(ht, hegel.Booleans()) {
			cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindGroup, ID: string(cfg.GroupScopes[0].ID), ResourceType: "AWS::S3::Bucket"}
		} else {
			cfg.ActiveScope = config.ActiveScope{Kind: config.ScopeKindRegion, ID: string(cfg.RegionScopes[0].ID), ResourceType: "AWS::S3::Bucket"}
		}
	}
	return cfg, creds
}

func TestDeleteCascadePreservesConfigInvariants(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		cfg, creds := drawDeleteWorld(ht)
		if issues := cfg.ValidateV3(nil); len(issues) > 0 {
			ht.Fatalf("generator produced an invalid config: %v", issues)
		}

		// Seed the plan from a random victim: a credential or a scope ref.
		plan := newDeletePlan(TableCredentials)
		if hegel.Draw(ht, hegel.Booleans()) || len(cfg.RegionScopes) == 0 {
			victim := cfg.Credentials[hegel.Draw(ht, hegel.Integers(0, len(cfg.Credentials)-1))]
			plan.addCredential(cfg, victim.ID)
		} else if len(cfg.GroupScopes) > 0 && hegel.Draw(ht, hegel.Booleans()) {
			plan.addTarget(cfg, config.ScopeRef{Kind: config.ScopeKindGroup, ID: string(cfg.GroupScopes[0].ID)})
		} else {
			victim := cfg.RegionScopes[hegel.Draw(ht, hegel.Integers(0, len(cfg.RegionScopes)-1))]
			plan.addTarget(cfg, config.ScopeRef{Kind: config.ScopeKindRegion, ID: string(victim.ID)})
		}
		plan.computeGroupMutations(cfg)

		activeWasPlanned := activeTargetDeleted(cfg.ActiveScope, plan)
		removedActive, _ := applyContextDeletePlan(&cfg, &creds, plan)

		// The single strongest check: the surviving config still satisfies
		// every ScopeIndex-enforced invariant (unique aliases, resolvable
		// credentials, non-empty groups, acyclic chains, valid reservations).
		if issues := cfg.ValidateV3(nil); len(issues) > 0 {
			ht.Fatalf("post-delete config violates invariants: %v\nplan: %+v", issues, plan)
		}

		// Referential closure beyond what validation can see.
		for _, rs := range cfg.RegionScopes {
			if _, dead := plan.CredentialIDs[rs.CredentialID]; dead {
				ht.Errorf("surviving scope %s references deleted credential %s", rs.ID, rs.CredentialID)
			}
		}
		for _, g := range cfg.GroupScopes {
			if len(g.RegionScopeIDs) == 0 {
				ht.Errorf("group %s survived with no members", g.ID)
			}
			for _, m := range g.RegionScopeIDs {
				if _, dead := plan.ResourceIDs[m]; dead {
					ht.Errorf("group %s kept deleted member %s", g.ID, m)
				}
			}
		}
		for _, r := range cfg.ScopeAliasReservations {
			if _, dead := plan.ResourceIDs[config.RegionScopeID(r.OwnerID)]; dead && r.OwnerKind == config.AliasOwnerRegionScope {
				ht.Errorf("reservation %q survived its deleted region scope", r.Alias)
			}
			if _, dead := plan.GroupIDs[config.GroupScopeID(r.OwnerID)]; dead && r.OwnerKind == config.AliasOwnerGroupScope {
				ht.Errorf("reservation %q survived its deleted group", r.Alias)
			}
		}
		for id := range plan.CredentialIDs {
			if _, ok := creds.SSORegistrations[id]; ok {
				ht.Errorf("sensitive creds survived deleted credential %s", id)
			}
		}
		if removedActive != activeWasPlanned {
			ht.Errorf("removedActive = %v, want %v", removedActive, activeWasPlanned)
		}
		if removedActive && cfg.ActiveScope != (config.ActiveScope{}) {
			ht.Errorf("active scope should clear when its target dies: %+v", cfg.ActiveScope)
		}
	}, hegel.WithTestCases(150))
}
