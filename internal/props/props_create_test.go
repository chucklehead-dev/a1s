package props

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const createTestSchema = `{
  "typeName": "AWS::S3::Bucket",
  "properties": {
    "BucketName": {"type": "string"},
    "VersioningConfiguration": {"type": "object", "default": {"Status": "Suspended"}},
    "RetentionDays": {"type": "integer"},
    "Tags": {"type": "array"},
    "AccessControl": {"type": "string"},
    "Arn": {"type": "string"}
  },
  "required": ["BucketName"],
  "readOnlyProperties": ["/properties/Arn"],
  "additionalProperties": false
}`

func TestParseSchemaForCreate(t *testing.T) {
	cs, ok := ParseSchemaForCreate(createTestSchema)
	if !ok {
		t.Fatal("ParseSchemaForCreate returned ok=false")
	}
	if want := []string{"BucketName"}; !reflect.DeepEqual(cs.Required, want) {
		t.Errorf("Required = %v, want %v", cs.Required, want)
	}
	if want := []string{"Arn"}; !reflect.DeepEqual(cs.ReadOnly, want) {
		t.Errorf("ReadOnly = %v, want %v", cs.ReadOnly, want)
	}
	if got := cs.Properties["RetentionDays"].Type; got != "integer" {
		t.Errorf("RetentionDays type = %q, want integer", got)
	}
	if cs.Properties["VersioningConfiguration"].Default == nil {
		t.Error("VersioningConfiguration default not parsed")
	}
}

func TestParseSchemaForCreate_ReadOnlyTopLevelOnly(t *testing.T) {
	// Only an EXACT top-level pointer makes a property read-only. "/properties/B/Nested"
	// marks a nested field read-only, so B stays writable (not excluded from create);
	// "/properties/A" and the redundant "/properties/A/Other" yield just "A".
	schema := `{"properties":{"A":{},"B":{}},"readOnlyProperties":["/properties/A","/properties/B/Nested","/properties/A/Other"]}`
	cs, ok := ParseSchemaForCreate(schema)
	if !ok {
		t.Fatal("ok=false")
	}
	if want := []string{"A"}; !reflect.DeepEqual(cs.ReadOnly, want) {
		t.Errorf("ReadOnly = %v, want %v (B is writable — only B/Nested is read-only)", cs.ReadOnly, want)
	}
}

func TestParseSchemaForCreate_Invalid(t *testing.T) {
	for _, schema := range []string{``, `not json`, `{"typeName":"x"}`, `{"properties":{}}`} {
		if _, ok := ParseSchemaForCreate(schema); ok {
			t.Errorf("ParseSchemaForCreate(%q) ok=true, want false", schema)
		}
	}
}

func TestBuildCreateSkeleton(t *testing.T) {
	cs, _ := ParseSchemaForCreate(createTestSchema)
	got := BuildCreateSkeleton(cs)
	want := `BucketName: ""  # required
VersioningConfiguration:  # default
  Status: Suspended

# --- optional (uncomment to set) ---
# AccessControl: ""
# RetentionDays: 0
# Tags: []
`
	if got != want {
		t.Errorf("skeleton mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestBuildCreateSkeleton_Deterministic(t *testing.T) {
	cs, _ := ParseSchemaForCreate(createTestSchema)
	first := BuildCreateSkeleton(cs)
	for i := 0; i < 5; i++ {
		if got := BuildCreateSkeleton(cs); got != first {
			t.Fatalf("non-deterministic skeleton on run %d", i)
		}
	}
}

func TestBuildCreateSkeleton_Empty(t *testing.T) {
	got := BuildCreateSkeleton(CreateSchema{})
	if !strings.HasPrefix(got, "# ") || strings.TrimSpace(got) == "" {
		t.Errorf("empty schema should yield a comment placeholder, got %q", got)
	}
}

const enrichedSchema = `{
  "properties": {
    "Name": {"type": "string", "minLength": 1, "maxLength": 64, "pattern": "^[a-zA-Z0-9_.-]+$"},
    "Type": {"type": "string", "enum": ["String", "StringList", "SecureString"]},
    "Tier": {"$ref": "#/definitions/Tier"},
    "Value": {"type": "string"},
    "Weight": {"type": "integer", "minimum": 1, "maximum": 100, "default": 10},
    "ResourceId": {"type": "string"}
  },
  "definitions": {"Tier": {"type": "string", "enum": ["Standard", "Advanced"]}},
  "required": ["Value", "Name"],
  "createOnlyProperties": ["/properties/Name", "/properties/Tier"],
  "readOnlyProperties": ["/properties/ResourceId"]
}`

func TestParseSchemaForCreate_CreateOnlyAndConstraints(t *testing.T) {
	cs, ok := ParseSchemaForCreate(enrichedSchema)
	if !ok {
		t.Fatal("ok=false")
	}
	if want := []string{"Name", "Tier"}; !reflect.DeepEqual(cs.CreateOnly, want) {
		t.Errorf("CreateOnly = %v, want %v", cs.CreateOnly, want)
	}
	// Tier's enum is declared on the referenced definition; the single-level $ref
	// resolve must surface it.
	if got := cs.Properties["Tier"].Enum; len(got) != 2 {
		t.Errorf("Tier enum not resolved from $ref: %v", got)
	}
	name := cs.Properties["Name"]
	if name.Pattern == "" || name.MinLength == nil || name.MaxLength == nil {
		t.Errorf("Name constraints not parsed: %+v", name)
	}
	w := cs.Properties["Weight"]
	if w.Minimum == nil || w.Maximum == nil {
		t.Errorf("Weight range not parsed: %+v", w)
	}
}

func TestBuildCreateSkeleton_Enriched(t *testing.T) {
	cs, _ := ParseSchemaForCreate(enrichedSchema)
	got := BuildCreateSkeleton(cs)

	// Create-only property is ACTIVE (uncommented), even though optional, with the
	// optional create-only tag wording.
	if !strings.Contains(got, "Tier: \"\"  # create-only, optional, comment out for default value") {
		t.Errorf("Tier not surfaced as an optional create-only property:\n%s", got)
	}
	// Required + create-only combine in the tag.
	if !strings.Contains(got, "Name: \"\"  # required, create-only") {
		t.Errorf("Name tag wrong:\n%s", got)
	}
	// Constraint hints precede their properties.
	for _, want := range []string{
		"# length: 1..64 chars",
		"# pattern: ^[a-zA-Z0-9_.-]+$",
		"# allowed: Standard | Advanced",
		"# range: >= 1, <= 100",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing hint %q in:\n%s", want, got)
		}
	}
	// Read-only property is excluded entirely.
	if strings.Contains(got, "ResourceId") {
		t.Errorf("read-only ResourceId leaked into the skeleton:\n%s", got)
	}
	// The whole thing is still valid YAML.
	var doc any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Errorf("skeleton is not valid YAML: %v\n%s", err, got)
	}
}

func TestDescriptionLines(t *testing.T) {
	// A long description wraps across lines but is NEVER truncated: every word
	// survives and there is no ellipsis.
	long := strings.TrimSpace(strings.Repeat("word ", 60))
	lines := descriptionLines(long, 40)
	if len(lines) < 2 {
		t.Fatalf("expected wrapping into multiple lines, got %d", len(lines))
	}
	joined := strings.Join(lines, " ")
	if strings.Contains(joined, "…") {
		t.Error("description must not be truncated with an ellipsis")
	}
	if got := len(strings.Fields(joined)); got != 60 {
		t.Errorf("word count changed under wrapping: got %d want 60", got)
	}
	for _, l := range lines {
		if len(l) > 40 && len(strings.Fields(l)) > 1 {
			t.Errorf("multi-word line exceeds width: %q", l)
		}
	}

	// Source newlines start a new wrapped block.
	if got := descriptionLines("first line.\nsecond line.", 100); len(got) != 2 ||
		got[0] != "first line." || got[1] != "second line." {
		t.Errorf("newline not preserved as a separate line: %v", got)
	}

	// A single overlong word (e.g. a URL) is kept whole rather than split.
	url := "https://example.com/" + strings.Repeat("a", 80)
	if got := descriptionLines(url, 40); len(got) != 1 || got[0] != url {
		t.Errorf("overlong word should stay whole: %v", got)
	}

	// Blank input yields nothing.
	if got := descriptionLines("  \n  ", 80); got != nil {
		t.Errorf("blank description should yield no lines, got %v", got)
	}
}

func TestJoinEnumTruncates(t *testing.T) {
	vals := make([]any, 0, 40)
	for i := 0; i < 40; i++ {
		vals = append(vals, "a-fairly-long-enum-value")
	}
	got := joinEnum(vals)
	if !strings.HasSuffix(got, "…") {
		t.Errorf("a large enum should be truncated with an ellipsis, got %q", got)
	}
	if len(got) > 90 {
		t.Errorf("truncated enum still too long (%d): %q", len(got), got)
	}
}

func TestValidateCreate(t *testing.T) {
	cs, _ := ParseSchemaForCreate(createTestSchema)
	tests := []struct {
		name    string
		body    string
		wantErr string // substring; "" => expect success
	}{
		{"valid", "BucketName: my-bucket\nAccessControl: Private\n", ""},
		{"empty", "   \n", "empty"},
		{"whitespace only", "\n\t \n", "empty"},
		{"bad yaml", "BucketName: : :\n", "invalid YAML"},
		{"non-mapping", "- a\n- b\n", "must be a mapping"},
		{"missing required", "AccessControl: Private\n", "missing required property"},
		{"read-only set", "BucketName: x\nArn: y\n", "read-only"},
		{"unknown prop", "BucketName: x\nBogus: 1\n", "unknown property"},
		{"schema type mismatch", "BucketName: 123\n", "schema validation failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ds, err := ValidateCreate(tt.body, createTestSchema, cs)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !strings.HasPrefix(ds, "{") {
					t.Errorf("desiredState not JSON: %q", ds)
				}
				return
			}
			if err == nil {
				t.Fatalf("want error containing %q, got nil (ds=%q)", tt.wantErr, ds)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestValidateCreate_NumberNormalization(t *testing.T) {
	// RetentionDays is an integer; a YAML int must validate and round-trip to JSON.
	cs, _ := ParseSchemaForCreate(createTestSchema)
	ds, err := ValidateCreate("BucketName: b\nRetentionDays: 7\n", createTestSchema, cs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(ds, `"RetentionDays":7`) {
		t.Errorf("RetentionDays not normalised in %q", ds)
	}
}

func TestValidateCreate_LenientWithoutSchema(t *testing.T) {
	// No raw schema and no parsed CreateSchema: syntax-only — any well-formed
	// mapping passes (so a missing/unavailable schema never blocks create).
	ds, err := ValidateCreate("Anything: goes\nNested:\n  ok: true\n", "", CreateSchema{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Contains([]bool{strings.Contains(ds, "Anything")}, true) {
		t.Errorf("desiredState missing content: %q", ds)
	}
}
