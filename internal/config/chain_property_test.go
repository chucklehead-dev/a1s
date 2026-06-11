package config

// Spec-propagated properties (specs/a1s.allium): AssumedRoleChainsAreAcyclic
// and NestedAssumedRoleDurationLimit. ScopeIndex must terminate on and flag
// every cyclic assume-role chain, accept every acyclic one, and enforce the
// chained-duration ceiling exactly when the source is itself assume-role.

import (
	"fmt"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

func assumeRole(id, source CredentialID, duration int32) Credential {
	return Credential{
		ID: id, Alias: string(id), Provider: CredentialProviderAssumeRole,
		AssumeRole: &AssumeRoleCredentialProvider{
			SourceCredentialID: source,
			RoleARN:            "arn:aws:iam::111111111111:role/R",
			DurationSeconds:    duration,
		},
	}
}

func TestAssumeRoleChainValidationProperties(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		cfg := Config{Version: CurrentConfigVersion, Credentials: []Credential{{
			ID: "base", Alias: "base", Provider: CredentialProviderSDKProfile,
			SDKProfile: &SDKProfileCredentialProvider{Profile: "p"},
		}}}

		// A random acyclic chain: each hop sources an earlier credential.
		hops := hegel.Draw(ht, hegel.Integers(1, 5))
		for i := 0; i < hops; i++ {
			source := cfg.Credentials[hegel.Draw(ht, hegel.Integers(0, len(cfg.Credentials)-1))].ID
			cfg.Credentials = append(cfg.Credentials,
				assumeRole(CredentialID(fmt.Sprintf("hop-%d", i)), source, 0))
		}
		if issues := cfg.ValidateV3(nil); len(issues) > 0 {
			ht.Fatalf("acyclic chain must validate, got %v", issues)
		}

		// Close a PROVABLE cycle (merely pointing at a later index is not
		// enough — that hop's own chain may still reach base): either a
		// self-loop, or an explicit two-node ring.
		victim := hegel.Draw(ht, hegel.Integers(1, hops))
		if victim == hops || hegel.Draw(ht, hegel.Booleans()) {
			cfg.Credentials[victim].AssumeRole.SourceCredentialID = cfg.Credentials[victim].ID
		} else {
			other := hegel.Draw(ht, hegel.Integers(victim+1, hops))
			cfg.Credentials[victim].AssumeRole.SourceCredentialID = cfg.Credentials[other].ID
			cfg.Credentials[other].AssumeRole.SourceCredentialID = cfg.Credentials[victim].ID
		}
		issues := cfg.ValidateV3(nil)
		found := false
		for _, issue := range issues {
			if strings.Contains(issue, "cycle") {
				found = true
			}
		}
		if !found {
			ht.Fatalf("cyclic chain at hop-%d must be flagged, got %v", victim-1, issues)
		}
	}, hegel.WithTestCases(100))
}

func TestNestedAssumeRoleDurationLimitProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		duration := int32(hegel.Draw(ht, hegel.Integers(0, 14400)))
		nested := hegel.Draw(ht, hegel.Booleans())

		cfg := Config{Version: CurrentConfigVersion, Credentials: []Credential{{
			ID: "base", Alias: "base", Provider: CredentialProviderSDKProfile,
			SDKProfile: &SDKProfileCredentialProvider{Profile: "p"},
		}}}
		source := CredentialID("base")
		if nested {
			cfg.Credentials = append(cfg.Credentials, assumeRole("mid", "base", 0))
			source = "mid"
		}
		cfg.Credentials = append(cfg.Credentials, assumeRole("leaf", source, duration))

		flagged := false
		for _, issue := range cfg.ValidateV3(nil) {
			if strings.Contains(issue, "durationSeconds cannot exceed") {
				flagged = true
			}
		}
		// The ceiling applies exactly when the SOURCE is itself assume-role
		// (AWS caps chained sessions at one hour); top-level assume-role may
		// use any non-negative duration.
		want := nested && duration > 3600
		if flagged != want {
			ht.Fatalf("duration=%d nested=%v: flagged=%v want %v", duration, nested, flagged, want)
		}
	}, hegel.WithTestCases(120))
}
