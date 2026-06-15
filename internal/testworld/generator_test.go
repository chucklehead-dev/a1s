package testworld

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hegel.dev/go/hegel"

	"github.com/chucklehead-dev/a1s/internal/props"
	"github.com/chucklehead-dev/a1s/internal/refs"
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

func TestDemoProfileGeneratesPhotogenicWorld(t *testing.T) {
	dir := writeMiniCorpus(t)
	world, err := Generate(GenerateOptions{Seed: 3, Profile: ProfileDemo, CorpusDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	assertWorldWellFormed(t, world)

	if len(world.Regions) != 1 {
		t.Errorf("regions = %v, want a single region", world.Regions)
	}
	// Demo worlds carry eight types: one primary photogenic type (the active
	// type) plus the synthetic AWS::Lambda::Function (invoke demo),
	// AWS::Kinesis::Stream (shard tailer demo), AWS::S3::Bucket
	// (object-browser drill), AWS::DynamoDB::Table (query-first viewer demo),
	// AWS::SQS::Queue (poll-modal demo), and AWS::CloudFormation::Stack
	// (stack-events demo), and AWS::EKS::Cluster (k9s handoff demo)
	// secondaries.
	if len(world.ResourceTypes) != 8 {
		t.Errorf("types = %d, want 8 (primary + Lambda + Kinesis + S3 + DynamoDB + SQS + CloudFormation Stack + EKS)", len(world.ResourceTypes))
	}
	if !hasType(world, "AWS::Lambda::Function") {
		t.Errorf("demo world missing AWS::Lambda::Function secondary type")
	}
	if !hasType(world, "AWS::Kinesis::Stream") {
		t.Errorf("demo world missing AWS::Kinesis::Stream secondary type")
	}
	if !hasType(world, "AWS::S3::Bucket") {
		t.Errorf("demo world missing AWS::S3::Bucket secondary type")
	}
	if !hasType(world, "AWS::DynamoDB::Table") {
		t.Errorf("demo world missing AWS::DynamoDB::Table secondary type")
	}
	if !hasType(world, "AWS::SQS::Queue") {
		t.Errorf("demo world missing AWS::SQS::Queue secondary type")
	}
	if !hasType(world, "AWS::CloudFormation::Stack") {
		t.Errorf("demo world missing AWS::CloudFormation::Stack secondary type")
	}
	if !hasType(world, "AWS::EKS::Cluster") {
		t.Errorf("demo world missing AWS::EKS::Cluster secondary type")
	}
	if got := len(world.Oracle.Identifiers); got != 8 {
		t.Errorf("rows = %d, want 8", got)
	}
	if len(world.StackEvents) == 0 {
		t.Errorf("demo world missing stack event fixtures")
	}
	if len(world.EKSClusters) == 0 {
		t.Errorf("demo world missing EKS cluster fixtures")
	}
	friendly := regexp.MustCompile(`^[a-z]+-[a-z]+$`)
	for _, id := range world.Oracle.Identifiers {
		if !friendly.MatchString(id) {
			t.Errorf("identifier %q is not a friendly word pair", id)
		}
	}

	again, err := Generate(GenerateOptions{Seed: 3, Profile: ProfileDemo, CorpusDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(again.Oracle.Identifiers, world.Oracle.Identifiers) {
		t.Errorf("identifiers must be deterministic per seed: %v vs %v",
			again.Oracle.Identifiers, world.Oracle.Identifiers)
	}
}

// TestDemoProfilePrefersPhotogenicTypes plants a corpus-filter-passing
// AWS::S3::Bucket beside the mini corpus and asserts the demo profile picks
// it over the rank-based fallback (and that no rng draw is involved: every
// seed picks the same type).
func TestDemoProfilePrefersPhotogenicTypes(t *testing.T) {
	dir := writeMiniCorpus(t)
	writeSchema(t, dir, "AWS::S3::Bucket", "BucketName", []string{"Arn", "Region", "Tags", "AccessControl"})
	for _, seed := range []int64{1, 2, 99} {
		world, err := Generate(GenerateOptions{Seed: seed, Profile: ProfileDemo, CorpusDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if world.Oracle.ActiveType != "AWS::S3::Bucket" {
			t.Errorf("seed %d active type = %q, want the preferred AWS::S3::Bucket", seed, world.Oracle.ActiveType)
		}
	}
}

// TestGeneratedDetailsCarryTagColumns: generated worlds (demo included) give
// Tags-bearing types two deterministic tags — Name (the identifier) and Env —
// in the CloudFormation list form, so tag columns (tag:Name, tag:Env) have
// demonstrable values when browsing a testworld/demo world.
func TestGeneratedDetailsCarryTagColumns(t *testing.T) {
	dir := writeMiniCorpus(t)
	world, err := Generate(GenerateOptions{Seed: 3, Profile: ProfileDemo, CorpusDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	tagged := 0
	for _, detail := range world.Details {
		tags := props.TagValues(detail.Properties)
		if tags == nil {
			continue
		}
		tagged++
		if tags["Name"] != detail.Identifier {
			t.Fatalf("tag Name = %q, want identifier %q", tags["Name"], detail.Identifier)
		}
		if env := tags["Env"]; env != "prod" && env != "staging" && env != "dev" {
			t.Fatalf("tag Env = %q, want one of prod/staging/dev", env)
		}
	}
	if tagged == 0 {
		t.Fatal("no generated detail carried tags; the mini corpus types all have Tags")
	}
}

// TestGenerateProvisioningVariants asserts the ProvisioningVariants knob
// relabels fixture provisioning behaviors deterministically and appends the
// schema-less type; the mock-side decode proof lives in mock_test.go.
func TestGenerateProvisioningVariants(t *testing.T) {
	world, err := Generate(GenerateOptions{Seed: 9, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t), ProvisioningVariants: true})
	if err != nil {
		t.Fatal(err)
	}
	assertWorldWellFormed(t, world)
	if len(world.Schemas) != 4 {
		t.Fatalf("schemas = %d, want 3 corpus types plus the schema-less type", len(world.Schemas))
	}
	if got := world.Schemas[0].ProvisioningType; got != "FULLY_MUTABLE" {
		t.Errorf("active type provisioning = %q, want FULLY_MUTABLE", got)
	}
	if got := world.Schemas[1].ProvisioningType; got != "IMMUTABLE" {
		t.Errorf("second type provisioning = %q, want IMMUTABLE", got)
	}
	if got := world.Schemas[2].ProvisioningType; got != "NON_PROVISIONABLE" {
		t.Errorf("third type provisioning = %q, want NON_PROVISIONABLE", got)
	}
	last := world.Schemas[3]
	if last.TypeName != SchemalessTypeName || last.Schema != "" {
		t.Errorf("schema-less fixture = %#v, want %s with no schema document", last, SchemalessTypeName)
	}
	if world.Oracle.Aliases["schemaless"] != SchemalessTypeName {
		t.Errorf("aliases = %#v, want schemaless → %s", world.Oracle.Aliases, SchemalessTypeName)
	}
	var schemalessListed bool
	for _, rt := range world.ResourceTypes {
		if rt.TypeName == SchemalessTypeName {
			schemalessListed = true
		}
	}
	if !schemalessListed {
		t.Errorf("resource types %#v do not include the schema-less type", world.ResourceTypes)
	}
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

// hasType reports whether the world registers the given CloudFormation type.
func hasType(world World, typeName string) bool {
	for _, rt := range world.ResourceTypes {
		if rt.TypeName == typeName {
			return true
		}
	}
	return false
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
		// A fixture may model a schema-less registry type (DescribeType
		// returns no Schema document); a present schema must be valid JSON.
		if schema.Schema != "" && !json.Valid([]byte(schema.Schema)) {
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

func TestGenerateRelationPair(t *testing.T) {
	dir := writeMiniCorpus(t)
	// Two REAL type names whose embedded-catalog relation
	// (UsagePlanKey /properties/UsagePlanId -> UsagePlan, jumpable) the mini
	// corpus can carry: relationPairTypes keys off the catalog by type NAME,
	// so the schemas themselves can stay synthetic. The other UsagePlanKey
	// ref (KeyId -> ApiKey) is skipped because its target is not in corpus.
	writeSchema(t, dir, "AWS::ApiGateway::UsagePlanKey", "Id", []string{"UsagePlanId", "KeyType"})
	writeSchema(t, dir, "AWS::ApiGateway::UsagePlan", "Id", []string{"Description", "UsagePlanName"})

	world, err := Generate(GenerateOptions{Seed: 5, CorpusDir: dir, RelationPair: true})
	if err != nil {
		t.Fatal(err)
	}
	assertWorldWellFormed(t, world)

	rel := world.Relation
	if rel == nil {
		t.Fatal("world.Relation not recorded")
	}
	if rel.SourceType != "AWS::ApiGateway::UsagePlanKey" || rel.TargetType != "AWS::ApiGateway::UsagePlan" || rel.Property != "UsagePlanId" {
		t.Fatalf("relation = %+v, want UsagePlanKey.UsagePlanId -> UsagePlan", rel)
	}
	if world.Oracle.ActiveType != rel.SourceType {
		t.Fatalf("active type = %q, want the relation source %q", world.Oracle.ActiveType, rel.SourceType)
	}

	targets := map[string]map[string]bool{} // scope -> target identifiers
	for _, d := range world.Details {
		if d.TypeName == rel.TargetType {
			if targets[d.Scope] == nil {
				targets[d.Scope] = map[string]bool{}
			}
			targets[d.Scope][d.Identifier] = true
		}
	}
	var sources int
	for _, d := range world.Details {
		if d.TypeName != rel.SourceType {
			continue
		}
		sources++
		var props map[string]any
		if err := json.Unmarshal([]byte(d.Properties), &props); err != nil {
			t.Fatalf("source detail %s: %v", d.Identifier, err)
		}
		seeded, _ := props[rel.Property].(string)
		if seeded == "" {
			t.Fatalf("source detail %s: property %s not seeded", d.Identifier, rel.Property)
		}
		if seeded != rel.TargetIdentifierByScope[d.Scope] {
			t.Errorf("source detail %s seeded %q, recorded %q", d.Identifier, seeded, rel.TargetIdentifierByScope[d.Scope])
		}
		if !targets[d.Scope][seeded] {
			t.Errorf("source detail %s references %q, not an existing same-scope target identifier", d.Identifier, seeded)
		}
	}
	if sources == 0 {
		t.Fatal("no source details generated")
	}
}

// TestGenerateRelationPairWithDerivation: when the first eligible pair's
// reference carries an ARN derivation recipe (here the real-catalog
// InvestigationGroup.RoleArn -> IAM::Role entry, granted because IAM ARNs
// embed the role name), the seeded value is a mock ARN EMBEDDING the target
// identifier, so extraction derives back exactly that identifier.
func TestGenerateRelationPairWithDerivation(t *testing.T) {
	dir := t.TempDir()
	writeSchema(t, dir, "AWS::AIOps::InvestigationGroup", "Arn", []string{"RoleArn", "Retention"})
	writeSchema(t, dir, "AWS::IAM::Role", "RoleName", []string{"Description", "Path"})

	world, err := Generate(GenerateOptions{Seed: 5, CorpusDir: dir, RelationPair: true})
	if err != nil {
		t.Fatal(err)
	}
	rel := world.Relation
	if rel == nil || rel.SourceType != "AWS::AIOps::InvestigationGroup" || rel.TargetType != "AWS::IAM::Role" {
		t.Fatalf("relation = %+v, want InvestigationGroup.RoleArn -> IAM::Role", rel)
	}
	for _, d := range world.Details {
		if d.TypeName != rel.SourceType {
			continue
		}
		var props map[string]any
		if err := json.Unmarshal([]byte(d.Properties), &props); err != nil {
			t.Fatal(err)
		}
		seeded, _ := props[rel.Property].(string)
		want := rel.TargetIdentifierByScope[d.Scope]
		if !strings.HasPrefix(seeded, "arn:") || !strings.HasSuffix(seeded, "/"+want) {
			t.Fatalf("seeded %q, want a mock ARN embedding %q", seeded, want)
		}
		rows := refs.Extract(refs.ForType(rel.SourceType), d.Properties)
		found := false
		for _, row := range rows {
			if row.Target == rel.TargetType && row.Value == want && row.Jumpable {
				found = true
			}
		}
		if !found {
			t.Fatalf("extraction rows %+v missing a jumpable derived row for %q", rows, want)
		}
	}
}

func TestGenerateSecondaryRelationPair(t *testing.T) {
	dir := t.TempDir()
	writeSchema(t, dir, "AWS::Redshift::Cluster", "ClusterName", []string{"IamRoles", "NodeType"})
	writeSchema(t, dir, "AWS::IAM::Role", "RoleName", []string{"Arn", "Path"})

	world, err := Generate(GenerateOptions{Seed: 5, CorpusDir: dir, SecondaryRelationPair: true})
	if err != nil {
		t.Fatal(err)
	}
	rel := world.Relation
	if rel == nil || rel.SourceType != "AWS::Redshift::Cluster" || rel.TargetType != "AWS::IAM::Role" {
		t.Fatalf("relation = %+v, want Redshift.Cluster.IamRoles -> IAM::Role", rel)
	}
	if rel.Property != "IamRoles" {
		t.Fatalf("relation property = %q, want IamRoles", rel.Property)
	}

	targetARNByScope := map[string]string{}
	for _, d := range world.Details {
		if d.TypeName != rel.TargetType {
			continue
		}
		var props map[string]any
		if err := json.Unmarshal([]byte(d.Properties), &props); err != nil {
			t.Fatal(err)
		}
		targetARNByScope[d.Scope], _ = props["Arn"].(string)
	}
	for _, d := range world.Details {
		if d.TypeName != rel.SourceType {
			continue
		}
		var props map[string]any
		if err := json.Unmarshal([]byte(d.Properties), &props); err != nil {
			t.Fatal(err)
		}
		seeded, _ := props[rel.Property].(string)
		if seeded == "" || seeded != targetARNByScope[d.Scope] {
			t.Fatalf("source %s seeded %q, want target Arn %q", d.Identifier, seeded, targetARNByScope[d.Scope])
		}
		rows := refs.Extract(refs.ForType(rel.SourceType), d.Properties)
		found := false
		for _, row := range rows {
			field, ok := row.SecondaryKeyField()
			if row.Target == rel.TargetType && row.Value == seeded && !row.Jumpable && ok && field == "Arn" {
				found = true
			}
		}
		if !found {
			t.Fatalf("extraction rows %+v missing scannable secondary row for %q", rows, seeded)
		}
	}
	for _, page := range world.ListResources {
		if page.TypeName != rel.TargetType {
			continue
		}
		for _, row := range page.Resources {
			var props map[string]any
			if err := json.Unmarshal([]byte(row.Properties), &props); err != nil {
				t.Fatal(err)
			}
			if props["Arn"] == "" {
				t.Fatalf("target list row %s missing Arn needed by secondary-key scan: %s", row.Identifier, row.Properties)
			}
		}
	}
}
