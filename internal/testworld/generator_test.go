package testworld

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

func TestLoadCorpusFiltersBombadilSafeTypes(t *testing.T) {
	dir := writeMiniCorpus(t)
	corpus, err := LoadCorpus(CorpusOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(corpus) != 3 {
		t.Fatalf("safe corpus length = %d, want 3", len(corpus))
	}
	for _, doc := range corpus {
		if doc.TypeName == "AWS::Mock::Unsafe" {
			t.Fatalf("unsafe schema was not filtered: %#v", doc)
		}
		if primaryIdentifierName(doc) == "" {
			t.Fatalf("schema %s has no primary identifier", doc.TypeName)
		}
	}
}

func TestGenerateWorldProperties(t *testing.T) {
	dir := writeMiniCorpus(t)
	hegel.Test(t, func(ht *hegel.T) {
		seed := hegel.Draw(ht, hegel.Integers[int64](1, 1000))
		profile := hegel.Draw(ht, hegel.SampledFrom(Profiles))
		world, err := Generate(GenerateOptions{Seed: seed, Profile: profile, CorpusDir: dir})
		if err != nil {
			ht.Fatalf("%v", err)
		}
		assertWorldWellFormed(ht, world)
	}, hegel.WithTestCases(20))
}

func TestMaterializeWritesScenarioConfigAndOracle(t *testing.T) {
	dir := writeMiniCorpus(t)
	world, err := Generate(GenerateOptions{Seed: 7, Profile: ProfilePromptAliases, CorpusDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Materialize(out, world); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"scenario.json",
		"oracle.json",
		"config/config.yaml",
		"config/credentials.yaml",
		"aws/config",
		"aws/credentials",
	} {
		if _, err := os.Stat(filepath.Join(out, rel)); err != nil {
			t.Fatalf("expected materialized file %s: %v", rel, err)
		}
	}
	roundTrip, err := LoadWorld(filepath.Join(out, "scenario.json"))
	if err != nil {
		t.Fatal(err)
	}
	if roundTrip.Seed != world.Seed || roundTrip.Oracle.ActiveType != world.Oracle.ActiveType {
		t.Fatalf("round trip mismatch: got %#v want %#v", roundTrip.Oracle, world.Oracle)
	}
}

func assertWorldWellFormed(t interface{ Fatalf(string, ...any) }, world World) {
	if world.Seed == 0 || world.SwarmProfile == "" {
		t.Fatalf("missing seed/profile: %#v", world)
	}
	if len(world.ResourceTypes) == 0 || len(world.Schemas) == 0 || len(world.Accounts) == 0 {
		t.Fatalf("missing required fixtures: %#v", world)
	}
	if world.Oracle.ActiveType == "" || world.Oracle.ActiveScope == "" || world.Oracle.ActiveScopeKind == "" {
		t.Fatalf("missing oracle active values: %#v", world.Oracle)
	}
	if len(world.Oracle.ExpectedColumns) == 0 {
		t.Fatalf("missing oracle columns: %#v", world.Oracle)
	}
	schemaByType := map[string]bool{}
	for _, schema := range world.Schemas {
		schemaByType[schema.TypeName] = true
		if !json.Valid([]byte(schema.Schema)) {
			t.Fatalf("schema for %s is not JSON", schema.TypeName)
		}
	}
	for _, rt := range world.ResourceTypes {
		if !schemaByType[rt.TypeName] {
			t.Fatalf("resource type %s has no schema", rt.TypeName)
		}
	}
	detailByKey := map[string]bool{}
	for _, detail := range world.Details {
		if detail.Identifier == "" || detail.TypeName == "" || detail.Region == "" {
			t.Fatalf("invalid detail: %#v", detail)
		}
		detailByKey[detail.Region+"|"+detail.TypeName+"|"+detail.Identifier] = true
	}
	for _, page := range world.ListResources {
		for _, resource := range page.Resources {
			if resource.Identifier == "" || !json.Valid([]byte(resource.Properties)) {
				t.Fatalf("invalid list resource: %#v", resource)
			}
			if !detailByKey[page.Region+"|"+page.TypeName+"|"+resource.Identifier] {
				t.Fatalf("list resource has no detail: %#v in page %#v", resource, page)
			}
		}
	}
	if len(world.Oracle.Identifiers) == 0 {
		t.Fatalf("oracle has no identifiers: %#v", world.Oracle)
	}
	for _, expected := range world.AWSMock.ExpectedCalls {
		if expected.Service == "" || expected.Operation == "" || expected.Min <= 0 {
			t.Fatalf("invalid expected call: %#v", expected)
		}
	}
}

func writeMiniCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSchema(t, dir, "AWS::Mock::Widget", "Id", []string{"Name", "Arn", "Enabled", "Count", "Tags"})
	writeSchema(t, dir, "AWS::Mock::Gadget", "GadgetId", []string{"Name", "Arn", "State", "Size", "Owner"})
	writeSchema(t, dir, "AWS::Mock::Thing", "ThingId", []string{"Name", "Arn", "Status", "Region", "Version"})
	unsafe := map[string]any{
		"typeName":          "AWS::Mock::Unsafe",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/Id"},
		"properties":        map[string]any{"Id": map[string]any{"type": "string"}},
		"handlers":          map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	writeJSONFixture(t, filepath.Join(dir, "AWS__Mock__Unsafe_schema.json"), unsafe)
	return dir
}

func writeSchema(t *testing.T, dir, typeName, idName string, extras []string) {
	t.Helper()
	props := map[string]any{idName: map[string]any{"type": "string"}}
	for _, name := range extras {
		props[name] = map[string]any{"type": "string"}
	}
	props["Enabled"] = map[string]any{"type": "boolean"}
	props["Count"] = map[string]any{"type": "integer"}
	props["Tags"] = map[string]any{"type": "array"}
	schema := map[string]any{
		"typeName":          typeName,
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/" + idName},
		"properties":        props,
		"handlers":          map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	filename := filepath.Join(dir, strings.ReplaceAll(typeName, "::", "__")+"_schema.json")
	writeJSONFixture(t, filename, schema)
}

func writeJSONFixture(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
