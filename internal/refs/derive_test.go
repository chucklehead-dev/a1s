package refs

import (
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// TestDeriveIdentifierARNShapes pins the arn-final-segment recipe over real
// ARN shapes. Path handling decision (documented in tools/refs/README.md):
// IAM "type/path/name" ARNs derive the LAST segment — the primary
// identifiers (RoleName, UserName, …) exclude the path, so path segments are
// stripped.
func TestDeriveIdentifierARNShapes(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  string
		ok    bool
	}{
		{"iam role", "arn:aws:iam::111111111111:role/AdminRole", "AdminRole", true},
		{"iam role with path", "arn:aws:iam::111111111111:role/service-role/team/AdminRole", "AdminRole", true},
		{"iam instance profile with path", "arn:aws:iam::111111111111:instance-profile/app/web-profile", "web-profile", true},
		{"kms key", "arn:aws:kms:us-east-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab", "1234abcd-12ab-34cd-56ef-1234567890ab", true},
		{"s3 bucket (empty region/account)", "arn:aws:s3:::my-bucket", "my-bucket", true},
		{"govcloud partition", "arn:aws-us-gov:iam::111111111111:role/AdminRole", "AdminRole", true},
		{"colon resource separator", "arn:aws:backup:us-east-1:111111111111:backup-vault:vault-name", "vault-name", true},
		{"colon then slash", "arn:aws:cognito-idp:us-east-1:111111111111:userpool/us-east-1_AbCd1234", "us-east-1_AbCd1234", true},
		{"bare resource (no separator)", "arn:aws:ec2:us-east-1:111111111111:vpc-anomaly", "vpc-anomaly", true},

		{"not an arn", "AdminRole", "", false},
		{"empty", "", "", false},
		{"arn prefix only", "arn:", "", false},
		{"too few fields", "arn:aws:iam:role", "", false},
		{"empty resource", "arn:aws:iam::111111111111:", "", false},
		{"trailing slash", "arn:aws:iam::111111111111:role/", "", false},
		{"trailing colon", "arn:aws:backup:us-east-1:111111111111:backup-vault:", "", false},
		{"uppercase prefix", "ARN:aws:iam::111111111111:role/AdminRole", "", false},
	}
	for _, tc := range cases {
		got, ok := DeriveIdentifier(DeriveARNFinalSegment, tc.value)
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: DeriveIdentifier(%q) = (%q, %v), want (%q, %v)", tc.name, tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

func TestDeriveIdentifierUnknownRecipe(t *testing.T) {
	if got, ok := DeriveIdentifier("not-a-recipe", "arn:aws:iam::1:role/r"); ok || got != "" {
		t.Fatalf("unknown recipe must not derive, got (%q, %v)", got, ok)
	}
}

// Property: derivation never yields an empty identifier, only fires on
// "arn:"-prefixed values with all six ARN fields, and the result is a suffix
// of the input free of '/' and ':' separators.
func TestProp_DeriveIdentifierSafety(t *testing.T) {
	partGen := hegel.SampledFrom([]string{"", "aws", "iam", "us-east-1", "111111111111",
		"role/Admin", "role/path/Admin", "key/uuid-1", "backup-vault:v1", "my-bucket", "role/", "vault:", ":", "/"})
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 7))
		parts := make([]string, 0, n+1)
		if hegel.Draw(ht, hegel.Booleans()) {
			parts = append(parts, "arn")
		}
		for i := 0; i < n; i++ {
			parts = append(parts, hegel.Draw(ht, partGen))
		}
		value := strings.Join(parts, ":")
		got, ok := DeriveIdentifier(DeriveARNFinalSegment, value)
		if !ok {
			if got != "" {
				ht.Fatalf("not-ok derivation returned %q", got)
			}
			return
		}
		if got == "" {
			ht.Fatalf("ok derivation yielded empty identifier for %q", value)
		}
		if !strings.HasPrefix(value, "arn:") || strings.Count(value, ":") < 5 {
			ht.Fatalf("derivation fired on a non-ARN value %q", value)
		}
		if !strings.HasSuffix(value, got) {
			ht.Fatalf("derived %q is not a suffix of %q", got, value)
		}
		if strings.ContainsAny(got, "/") {
			ht.Fatalf("derived %q still contains a path separator", got)
		}
	})
}

// Catalog regression: ARN derivation only ADDS jumpable entries — every
// previously-jumpable entry (no recipe) is untouched, every derived entry is
// jumpable with a recorded target path, and the counts pin the generated
// asset (regenerate via go run ./tools/refs/genasset).
func TestCatalogDerivationRegression(t *testing.T) {
	const (
		wantPlainJumpable = 2132 // the pre-derivation jumpable set, unchanged
		wantDerived       = 806
	)
	plain, derived := 0, 0
	for _, tn := range catalogTypeNames() {
		for _, ref := range ForType(tn) {
			switch {
			case ref.Derive == "" && ref.Jumpable:
				plain++
			case ref.Derive != "":
				derived++
				if !ref.Jumpable {
					t.Errorf("%s %s: derive recipe without jumpable", tn, ref.Path)
				}
				if ref.Derive != DeriveARNFinalSegment {
					t.Errorf("%s %s: unknown recipe %q", tn, ref.Path, ref.Derive)
				}
				if ref.TargetPath == "" {
					t.Errorf("%s %s: derived entry without targetPath", tn, ref.Path)
				}
			}
		}
	}
	if plain != wantPlainJumpable {
		t.Errorf("plain jumpable entries = %d, want %d (previously-jumpable set must not change)", plain, wantPlainJumpable)
	}
	if derived != wantDerived {
		t.Errorf("derived entries = %d, want %d", derived, wantDerived)
	}
}

func catalogTypeNames() []string {
	names := make([]string, 0, len(catalog))
	for tn := range catalog {
		names = append(names, tn)
	}
	return names
}
