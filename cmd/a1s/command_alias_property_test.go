package main

// Spec-propagated property (specs/a1s.allium): ResourceTypeAliasesDoNotShadowBuiltins.
// config.ValidateV3 must flag a resourceTypeAliases entry as conflicting with
// a built-in command alias exactly when its trimmed spelling collides with one
// of builtinCommandAliases() — for ARBITRARY mixes of safe and colliding
// aliases, including whitespace-padded spellings that only collide after the
// trim indexResourceTypeAliases applies.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/config"
)

func TestResourceTypeAliasesNeverShadowBuiltinsProperty(t *testing.T) {
	builtins := builtinCommandAliases()
	// Safe spellings, disjoint from every built-in (TestContextAliasesAreNot-
	// BuiltinCommands guards the vocabulary; this is a static fixture).
	safe := []string{"buckets", "tables", "vpcs", "fns"}
	for _, s := range safe {
		if slices.Contains(builtins, s) {
			t.Fatalf("fixture alias %q is a built-in; pick another", s)
		}
	}

	hegel.Test(t, func(ht *hegel.T) {
		aliases := map[string]string{}
		colliding := map[string]bool{} // raw (possibly padded) colliding spellings

		for i := 0; i < hegel.Draw(ht, hegel.Integers(0, 3)); i++ {
			aliases[safe[hegel.Draw(ht, hegel.Integers(0, len(safe)-1))]] = "AWS::S3::Bucket"
		}
		for i := 0; i < hegel.Draw(ht, hegel.Integers(0, 2)); i++ {
			raw := builtins[hegel.Draw(ht, hegel.Integers(0, len(builtins)-1))]
			if hegel.Draw(ht, hegel.Booleans()) {
				raw = " " + raw + " " // collides only after trimming
			}
			aliases[raw] = "AWS::DynamoDB::Table"
			colliding[raw] = true
		}

		cfg := config.Config{Version: config.CurrentConfigVersion, ResourceTypeAliases: aliases}
		issues := cfg.ValidateV3(builtins)

		// Every colliding spelling is flagged, quoting the RAW alias (the
		// exact wording indexResourceTypeAliases emits).
		for alias := range colliding {
			want := fmt.Sprintf("resourceTypeAliases[%q]: conflicts with built-in command alias", alias)
			if !slices.Contains(issues, want) {
				ht.Errorf("missing issue %q in %v", want, issues)
			}
		}
		// And nothing else is: a collision is flagged IFF one exists.
		flagged := 0
		for _, issue := range issues {
			if strings.Contains(issue, "conflicts with built-in command alias") {
				flagged++
			}
		}
		if flagged != len(colliding) {
			ht.Errorf("flagged %d collision issues, want %d (aliases=%v issues=%v)",
				flagged, len(colliding), aliases, issues)
		}
	}, hegel.WithTestCases(150))
}
