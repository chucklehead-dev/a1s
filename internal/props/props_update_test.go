package props

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const updateTestSchema = `{
  "typeName": "AWS::S3::Bucket",
  "properties": {
    "BucketName": {"type": "string"},
    "VersioningStatus": {"type": "string"},
    "RetentionDays": {"type": "integer"},
    "Public": {"type": "boolean"},
    "Arn": {"type": "string"}
  },
  "required": ["BucketName"],
  "createOnlyProperties": ["/properties/BucketName"],
  "readOnlyProperties": ["/properties/Arn"]
}`

func mustUpdateSchema(t *testing.T) CreateSchema {
	t.Helper()
	cs, ok := ParseSchemaForCreate(updateTestSchema)
	if !ok {
		t.Fatal("ParseSchemaForCreate returned ok=false")
	}
	return cs
}

func TestComputePatch(t *testing.T) {
	cases := []struct {
		name           string
		current        string
		desired        string
		wantEmpty      bool
		mustContainOps []string
	}{
		{
			name:           "replace",
			current:        `{"A":"x"}`,
			desired:        `{"A":"y"}`,
			mustContainOps: []string{`"op":"replace"`, `"path":"/A"`, `"value":"y"`},
		},
		{
			name:           "add",
			current:        `{"A":"x"}`,
			desired:        `{"A":"x","B":1}`,
			mustContainOps: []string{`"op":"add"`, `"path":"/B"`},
		},
		{
			name:           "remove",
			current:        `{"A":"x","B":1}`,
			desired:        `{"A":"x"}`,
			mustContainOps: []string{`"op":"remove"`, `"path":"/B"`},
		},
		{
			name:      "noop",
			current:   `{"A":"x","B":[1,2]}`,
			desired:   `{"A":"x","B":[1,2]}`,
			wantEmpty: true,
		},
		{
			name:           "replace with falsy value emits explicit null/false",
			current:        `{"Public":true}`,
			desired:        `{"Public":false}`,
			mustContainOps: []string{`"op":"replace"`, `"value":false`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ComputePatch(tc.current, tc.desired)
			if err != nil {
				t.Fatalf("ComputePatch: %v", err)
			}
			if tc.wantEmpty {
				if got != "" {
					t.Errorf("expected empty patch, got %q", got)
				}
				return
			}
			if got == "" {
				t.Fatal("expected non-empty patch")
			}
			// Must be a valid JSON array.
			var arr []map[string]any
			if err := json.Unmarshal([]byte(got), &arr); err != nil {
				t.Fatalf("patch is not a JSON array: %v (%s)", err, got)
			}
			for _, sub := range tc.mustContainOps {
				if !strings.Contains(got, sub) {
					t.Errorf("patch %q missing %q", got, sub)
				}
			}
		})
	}
}

func TestValidateUpdateValid(t *testing.T) {
	cs := mustUpdateSchema(t)
	current := `{"BucketName":"b","VersioningStatus":"Suspended","Arn":"arn:x"}`
	body := "BucketName: b\nVersioningStatus: Enabled\nArn: arn:x\n"
	desired, patch, err := ValidateUpdate(body, current, updateTestSchema, cs)
	if err != nil {
		t.Fatalf("ValidateUpdate: %v", err)
	}
	if !strings.Contains(patch, `"path":"/VersioningStatus"`) || !strings.Contains(patch, `"value":"Enabled"`) {
		t.Errorf("patch did not target VersioningStatus: %s", patch)
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(desired), &d); err != nil {
		t.Fatalf("desired not JSON: %v", err)
	}
	if d["VersioningStatus"] != "Enabled" {
		t.Errorf("desired VersioningStatus = %v, want Enabled", d["VersioningStatus"])
	}
}

func TestValidateUpdateReadOnlyRejected(t *testing.T) {
	cs := mustUpdateSchema(t)
	current := `{"BucketName":"b","Arn":"arn:original"}`
	body := "BucketName: b\nArn: arn:tampered\n"
	if _, _, err := ValidateUpdate(body, current, updateTestSchema, cs); err == nil {
		t.Fatal("expected error modifying read-only Arn")
	} else if !strings.Contains(err.Error(), "read-only") {
		t.Errorf("error %q should mention read-only", err)
	}
}

func TestValidateUpdateReadOnlyRemovalRejected(t *testing.T) {
	cs := mustUpdateSchema(t)
	current := `{"BucketName":"b","Arn":"arn:x"}`
	body := "BucketName: b\n" // Arn dropped
	if _, _, err := ValidateUpdate(body, current, updateTestSchema, cs); err == nil {
		t.Fatal("expected error removing read-only Arn")
	}
}

func TestValidateUpdateNoChanges(t *testing.T) {
	cs := mustUpdateSchema(t)
	current := `{"BucketName":"b","VersioningStatus":"Enabled","Arn":"arn:x"}`
	body := "BucketName: b\nVersioningStatus: Enabled\nArn: arn:x\n"
	if _, _, err := ValidateUpdate(body, current, updateTestSchema, cs); !errors.Is(err, ErrNoChanges) {
		t.Errorf("expected ErrNoChanges, got %v", err)
	}
}

func TestValidateUpdateEmpty(t *testing.T) {
	cs := mustUpdateSchema(t)
	if _, _, err := ValidateUpdate("   \n", `{"BucketName":"b"}`, updateTestSchema, cs); err == nil {
		t.Error("expected error for empty document")
	}
}

// A write-only required property (e.g. a DB master password) is never returned by
// GetResource, so it's absent from the current state and the edit document. The
// update validation must NOT enforce `required` against it — otherwise every edit
// of such a type is blocked.
func TestValidateUpdateAllowsMissingWriteOnlyRequired(t *testing.T) {
	schema := `{"properties":{"BucketName":{"type":"string"},"MasterUserPassword":{"type":"string"},"Tag":{"type":"string"}},"required":["BucketName","MasterUserPassword"]}`
	cs, _ := ParseSchemaForCreate(schema)
	current := `{"BucketName":"b","Tag":"old"}` // MasterUserPassword absent (write-only)
	body := "BucketName: b\nTag: new\n"
	_, patch, err := ValidateUpdate(body, current, schema, cs)
	if err != nil {
		t.Fatalf("a missing write-only required property must not block an update: %v", err)
	}
	if !strings.Contains(patch, "/Tag") {
		t.Errorf("patch should target the changed Tag: %s", patch)
	}
}

// additionalProperties:false plus an undeclared property in the LIVE state must not
// block the edit (the patch baseline is the live, valid resource).
func TestValidateUpdateAllowsUndeclaredLiveProperty(t *testing.T) {
	schema := `{"properties":{"BucketName":{"type":"string"},"Tag":{"type":"string"}},"additionalProperties":false}`
	cs, _ := ParseSchemaForCreate(schema)
	current := `{"BucketName":"b","Tag":"old","Region":"us-east-1"}` // Region undeclared
	body := "BucketName: b\nTag: new\nRegion: us-east-1\n"
	_, patch, err := ValidateUpdate(body, current, schema, cs)
	if err != nil {
		t.Fatalf("an undeclared live property must not block an update: %v", err)
	}
	if !strings.Contains(patch, "/Tag") {
		t.Errorf("patch should target the changed Tag: %s", patch)
	}
}

// Relaxing required/additionalProperties must NOT weaken per-property constraint
// validation: an invalid enum value the user typed is still rejected.
func TestValidateUpdateStillEnforcesValueConstraints(t *testing.T) {
	schema := `{"properties":{"Status":{"type":"string","enum":["A","B"]}},"additionalProperties":false}`
	cs, _ := ParseSchemaForCreate(schema)
	if _, _, err := ValidateUpdate("Status: BAD\n", `{"Status":"A"}`, schema, cs); err == nil {
		t.Error("an invalid enum value must still be rejected after relaxation")
	}
}

func TestUnifiedDiff(t *testing.T) {
	// Render helper: marker per op, joined, for readable assertions.
	render := func(dl []DiffLine) string {
		var b strings.Builder
		for _, d := range dl {
			switch d.Op {
			case DiffDelete:
				b.WriteString("-" + d.Text + "\n")
			case DiffInsert:
				b.WriteString("+" + d.Text + "\n")
			default:
				b.WriteString(" " + d.Text + "\n")
			}
		}
		return b.String()
	}

	// A single changed line keeps context and shows the del before the ins.
	got := render(UnifiedDiff("A: 1\nB: 2\nC: 3\n", "A: 1\nB: 9\nC: 3\n"))
	want := " A: 1\n-B: 2\n+B: 9\n C: 3\n"
	if got != want {
		t.Errorf("changed-line diff:\n got %q\nwant %q", got, want)
	}

	// Pure addition at the end.
	if got := render(UnifiedDiff("A: 1\n", "A: 1\nB: 2\n")); got != " A: 1\n+B: 2\n" {
		t.Errorf("add diff = %q", got)
	}
	// Pure deletion.
	if got := render(UnifiedDiff("A: 1\nB: 2\n", "A: 1\n")); got != " A: 1\n-B: 2\n" {
		t.Errorf("delete diff = %q", got)
	}
	// Identical → all context.
	for _, d := range UnifiedDiff("X: 1\nY: 2\n", "X: 1\nY: 2\n") {
		if d.Op != DiffEqual {
			t.Errorf("identical inputs should be all-context, got op %v", d.Op)
		}
	}
	// Empty sides.
	if dl := UnifiedDiff("", ""); dl != nil {
		t.Errorf("empty/empty should be nil, got %v", dl)
	}
	if got := render(UnifiedDiff("", "A: 1\n")); got != "+A: 1\n" {
		t.Errorf("empty→nonempty = %q", got)
	}
	if got := render(UnifiedDiff("A: 1\n", "")); got != "-A: 1\n" {
		t.Errorf("nonempty→empty = %q", got)
	}
}

func TestRelaxSchemaForUpdate(t *testing.T) {
	got := relaxSchemaForUpdate(`{"properties":{"A":{"type":"string"}},"required":["A"],"additionalProperties":false}`)
	if strings.Contains(got, "required") || strings.Contains(got, "additionalProperties") {
		t.Errorf("relaxed schema still carries required/additionalProperties: %s", got)
	}
	if !strings.Contains(got, "properties") {
		t.Errorf("relaxed schema dropped properties: %s", got)
	}
	// Unparseable schema is returned unchanged.
	if relaxSchemaForUpdate("not json") != "not json" {
		t.Error("relaxSchemaForUpdate should pass through an unparseable schema")
	}
}

func TestBuildEditDocument(t *testing.T) {
	cs := mustUpdateSchema(t)
	current := `{"BucketName":"b","VersioningStatus":"Enabled","Arn":"arn:aws:s3:::b"}`
	doc := BuildEditDocument(current, cs)

	// Annotations present on the right properties.
	if !strings.Contains(doc, "read-only") {
		t.Errorf("doc missing read-only annotation:\n%s", doc)
	}
	if !strings.Contains(doc, "create-only") {
		t.Errorf("doc missing create-only annotation:\n%s", doc)
	}

	// Writable properties precede read-only ones.
	if iVS, iArn := strings.Index(doc, "VersioningStatus"), strings.Index(doc, "Arn:"); iVS < 0 || iArn < 0 || iVS > iArn {
		t.Errorf("writable props should precede read-only:\n%s", doc)
	}

	// Round-trips: parsing the document back yields the original values
	// (comments are ignored), so closing unchanged validates to no-op.
	_, patch, err := ValidateUpdate(doc, current, updateTestSchema, cs)
	if !errors.Is(err, ErrNoChanges) {
		t.Errorf("unedited edit document should be a no-op, got patch=%q err=%v", patch, err)
	}
}

func TestBuildEditDocumentFallbackUnparseable(t *testing.T) {
	cs := mustUpdateSchema(t)
	// Not a JSON object: falls back to plain YAML (PropertiesToYAML), which for
	// invalid JSON returns the raw text.
	if got := BuildEditDocument("not json", cs); got == "" {
		t.Error("expected non-empty fallback document")
	}
}

func TestBuildEditDocumentNoSchemaIsPlain(t *testing.T) {
	current := `{"A":"x","B":2}`
	doc := BuildEditDocument(current, CreateSchema{})
	var m map[string]any
	if err := yaml.Unmarshal([]byte(doc), &m); err != nil {
		t.Fatalf("doc not valid YAML: %v\n%s", doc, err)
	}
	if !reflect.DeepEqual(m, map[string]any{"A": "x", "B": 2}) {
		t.Errorf("plain edit doc round-trip mismatch: %#v", m)
	}
}
