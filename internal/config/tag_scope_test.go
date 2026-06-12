package config

import (
	"reflect"
	"testing"
)

// tagScopeBaseConfig is a minimal valid config with one region scope and one
// group for tag scopes to base on.
func tagScopeBaseConfig() Config {
	return Config{
		Credentials: []Credential{{ID: "creds", Provider: CredentialProviderSDKProfile}},
		RegionScopes: []RegionScope{
			{ID: "prod-use1", Alias: "prod", CredentialID: "creds", Region: "us-east-1"},
		},
		GroupScopes: []GroupScope{{
			ID:             "prod-all",
			Alias:          "all-prod",
			RegionScopeIDs: []RegionScopeID{"prod-use1"},
		}},
	}
}

var tagScopeBuiltins = []string{"creds", "credentials", "scope", "scopes", "aliases", "alias", "q!"}

// TestTagScopeIndexValid: tag scopes over both base kinds index cleanly, the
// alias joins the shared browse-target namespace as a tag ref, and explicit
// reservations with the tagScope owner kind are honoured.
func TestTagScopeIndexValid(t *testing.T) {
	cfg := tagScopeBaseConfig()
	cfg.TagScopes = []TagScope{
		{
			ID:                "tagged-prod",
			Alias:             "prod-tagged",
			BaseRegionScopeID: "prod-use1",
			Filters:           []TagFilterEntry{{Key: "env", Values: []string{"prod"}}},
			Accent:            "208",
		},
		{
			ID:               "team-x",
			Alias:            "teamx",
			BaseGroupScopeID: "prod-all",
			Filters:          []TagFilterEntry{{Key: "team"}}, // bare key: "tag exists"
		},
	}
	cfg.ScopeAliasReservations = []ScopeAliasReservation{
		{Alias: "prod-tagged", OwnerKind: AliasOwnerTagScope, OwnerID: "tagged-prod"},
	}

	idx, issues := cfg.ScopeIndex(tagScopeBuiltins)
	if len(issues) != 0 {
		t.Fatalf("ScopeIndex issues: %v", issues)
	}
	if got := len(idx.TagScopes); got != 2 {
		t.Fatalf("indexed %d tag scopes, want 2", got)
	}
	for alias, wantID := range map[string]TagScopeID{"prod-tagged": "tagged-prod", "teamx": "team-x"} {
		ref, ok := idx.ScopeByAlias(alias)
		if !ok || ref.Kind != ScopeKindTag || ref.ID != string(wantID) {
			t.Errorf("ScopeByAlias(%q) = %#v,%v, want tag ref %q", alias, ref, ok, wantID)
		}
		if id, ok := ref.TagScopeID(); !ok || id != wantID {
			t.Errorf("TagScopeID() = %q,%v, want %q", id, ok, wantID)
		}
	}
}

// TestTagScopeIndexIssues exercises every tag-scope validation: missing id,
// duplicate id, missing base, two bases, dangling bases, empty filters,
// blank filter keys, and alias collisions across scope kinds.
func TestTagScopeIndexIssues(t *testing.T) {
	cfg := tagScopeBaseConfig()
	cfg.TagScopes = []TagScope{
		{ID: "", Alias: "no-id", Filters: nil},
		{ID: "dup", Alias: "dup-a", BaseRegionScopeID: "prod-use1", BaseGroupScopeID: "prod-all", Filters: []TagFilterEntry{{Key: " "}}},
		{ID: "dup", Alias: "dup-b", BaseRegionScopeID: "missing-scope", Filters: []TagFilterEntry{{Key: "env"}}},
		{ID: "dangling-group", Alias: "prod", BaseGroupScopeID: "missing-group", Filters: []TagFilterEntry{{Key: "env"}}},
	}

	_, issues := cfg.ScopeIndex(tagScopeBuiltins)
	for _, want := range []string{
		`tagScopes[0]: id is required`,
		`tagScopes[0]: exactly one of baseRegionScopeId or baseGroupScopeId is required`,
		`tagScopes[0]: filters must not be empty`,
		`tagScopes[1]: baseRegionScopeId and baseGroupScopeId are mutually exclusive`,
		`tagScopes[1].filters[0]: key is required`,
		`tagScopes[2]: duplicate id "dup" first used by tagScopes[1]`,
		`tagScopes[2]: baseRegionScopeId "missing-scope" does not exist`,
		`tagScopes[3]: baseGroupScopeId "missing-group" does not exist`,
		`tagScopes[3]: alias "prod" already belongs to regionScopes["prod-use1"]`,
	} {
		if !containsString(issues, want) {
			t.Errorf("missing issue %q in %v", want, issues)
		}
	}
}

// TestTagScopeAliasSharedNamespaceCollision: a region scope cannot take an
// alias a tag scope already owns — the namespace is one map, first come
// first served in index order (tag scopes index after groups).
func TestTagScopeAliasSharedNamespaceCollision(t *testing.T) {
	cfg := tagScopeBaseConfig()
	cfg.TagScopes = []TagScope{{
		ID:                "tagged",
		Alias:             "all-prod", // collides with the group alias
		BaseRegionScopeID: "prod-use1",
		Filters:           []TagFilterEntry{{Key: "env"}},
	}}
	_, issues := cfg.ScopeIndex(tagScopeBuiltins)
	want := `tagScopes[0]: alias "all-prod" already belongs to groupScopes["prod-all"]`
	if !containsString(issues, want) {
		t.Errorf("missing issue %q in %v", want, issues)
	}
}

// TestTagScopeCloneRoundTrip: Clone (the YAML round-trip persistence uses)
// preserves tag scopes deeply, including filter values and the accent.
func TestTagScopeCloneRoundTrip(t *testing.T) {
	cfg := tagScopeBaseConfig()
	cfg.TagScopes = []TagScope{{
		ID:                "tagged-prod",
		Alias:             "prod-tagged",
		BaseRegionScopeID: "prod-use1",
		Filters: []TagFilterEntry{
			{Key: "env", Values: []string{"prod", "staging"}},
			{Key: "team"},
		},
		Accent: "#d20f39",
	}}

	clone, err := cfg.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(clone.TagScopes, cfg.TagScopes) {
		t.Fatalf("clone tag scopes = %#v, want %#v", clone.TagScopes, cfg.TagScopes)
	}
	clone.TagScopes[0].Filters[0].Values[0] = "mutated"
	if cfg.TagScopes[0].Filters[0].Values[0] != "prod" {
		t.Fatal("Clone shares filter value backing arrays with the original")
	}
}
