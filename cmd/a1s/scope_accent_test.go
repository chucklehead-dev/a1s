package main

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/chucklehead-dev/a1s/internal/app/contexts"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/config"
)

// scopeAccentModel builds a model over the east/west/both fixture decorated
// with accents: the shared credential carries one, "east" overrides it with
// its own, "west" inherits the credential's, and the group has its own.
func scopeAccentModel(t *testing.T) model {
	t.Helper()
	cfg := activeTargetGroupConfig()
	cfg.ActiveScope = config.ActiveScope{} // activation is the unit under test
	cfg.Credentials[0].Accent = "#ff0000"
	cfg.RegionScopes[0].Accent = "5" // east: scope wins over credential
	cfg.GroupScopes[0].Accent = "94"
	idx, issues := cfg.ScopeIndex(builtinCommandAliases())
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	st, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(st, cfg, config.Creds{})
	m.contexts.Index = idx
	m.contexts.Runtime = contexts.NewRuntime(idx, &fakeCredentialResolver{providers: map[config.CredentialID]aws.CredentialsProvider{
		"sdk": staticProvider("sdk-key"),
	}})
	return m
}

// accentRender renders a probe string through the Styles value an accent
// palette would produce, for byte-exact comparison.
func accentRender(accent string) string {
	p := theme.Default
	if accent != "" {
		p.Accent = accent
	}
	return theme.FromPalette(p).Accent.Render("x")
}

// assertLiveAccent checks the accent override landed in EVERY live Styles
// copy: the model's, and the browse/contexts Session value copies (mutate
// reads browse's Session through its embedded Host).
func assertLiveAccent(t *testing.T, m *model, accent, label string) {
	t.Helper()
	if m.scopeAccent != accent {
		t.Errorf("%s: scopeAccent = %q, want %q", label, m.scopeAccent, accent)
	}
	want := accentRender(accent)
	if got := m.styles.Accent.Render("x"); got != want {
		t.Errorf("%s: m.styles accent = %q, want %q", label, got, want)
	}
	if got := m.browse.Session.Styles.Accent.Render("x"); got != want {
		t.Errorf("%s: browse Session accent = %q, want %q", label, got, want)
	}
	if got := m.contexts.Session.Styles.Accent.Render("x"); got != want {
		t.Errorf("%s: contexts Session accent = %q, want %q", label, got, want)
	}
}

// TestScopeAccentActivationPrecedence drives the activation ladder through
// the three accent sources: scope accent beats credential accent, a scope
// without one inherits its credential's, and a group applies only its own.
// Re-activation between targets swaps the override; only the accent role
// changes (dim renders identically throughout).
func TestScopeAccentActivationPrecedence(t *testing.T) {
	m := scopeAccentModel(t)
	defaultDim := m.styles.Dim.Render("x")

	if _, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}, "AWS::S3::Bucket", false); !ok {
		t.Fatal("activate east failed")
	}
	assertLiveAccent(t, &m, "5", "east (scope accent wins)")

	if _, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "west"}, "AWS::S3::Bucket", false); !ok {
		t.Fatal("activate west failed")
	}
	assertLiveAccent(t, &m, "#ff0000", "west (credential accent inherited)")

	if _, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindGroup, ID: "both"}, "AWS::S3::Bucket", false); !ok {
		t.Fatal("activate group failed")
	}
	assertLiveAccent(t, &m, "94", "group (its own accent)")

	if got := m.styles.Dim.Render("x"); got != defaultDim {
		t.Errorf("dim drifted under accent override: %q != %q", got, defaultDim)
	}
}

// TestScopeAccentDeactivationRestores tears the active context down and
// expects the theme accent back in every live copy.
func TestScopeAccentDeactivationRestores(t *testing.T) {
	m := scopeAccentModel(t)
	if _, ok := m.activateTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}, "AWS::S3::Bucket", false); !ok {
		t.Fatal("activate east failed")
	}
	assertLiveAccent(t, &m, "5", "east active")

	m.clearActiveContextAfterDelete()

	assertLiveAccent(t, &m, "", "deactivated")
	if got, want := m.styles.Accent.Render("x"), theme.FromPalette(theme.Default).Accent.Render("x"); got != want {
		t.Errorf("deactivation accent = %q, want the theme default %q", got, want)
	}
}

// TestScopeAccentInvalidValuesIgnored: an invalid scope accent falls back to
// the credential's; invalid everywhere falls back to the theme accent.
func TestScopeAccentInvalidValuesIgnored(t *testing.T) {
	m := scopeAccentModel(t)
	m.contexts.Index.RegionScopes["east"] = config.RegionScope{
		ID: "east", Alias: "east", CredentialID: "sdk", Region: "us-east-1", Accent: "purple",
	}
	if got := m.scopeAccentForTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}); got != "#ff0000" {
		t.Errorf("invalid scope accent should fall back to the credential's, got %q", got)
	}

	cred := m.contexts.Index.Credentials["sdk"]
	cred.Accent = "not-a-color"
	m.contexts.Index.Credentials["sdk"] = cred
	if got := m.scopeAccentForTarget(config.ScopeRef{Kind: config.ScopeKindRegion, ID: "east"}); got != "" {
		t.Errorf("invalid accents everywhere should fall back to the theme accent, got %q", got)
	}
}
