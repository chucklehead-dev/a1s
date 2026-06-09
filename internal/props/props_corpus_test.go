package props

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The cfn_schemas/ corpus is a large set of real CloudFormation resource-type
// schemas (one JSON file per type). It is an OPTIONAL fixture — these tests skip
// cleanly when it is absent (it may not be committed) — and exists to fuzz the
// create helpers against real-world schema shapes ($ref properties, nested
// readOnly pointers, enums, oneOf/anyOf, deep definitions) that the hand-written
// fixtures don't cover. The contract under test: ParseSchemaForCreate /
// BuildCreateSkeleton / ValidateCreate never panic and always produce a valid,
// read-only-free YAML skeleton, on every real schema.

// findCorpus returns the cfn_schemas dir relative to the package dir, or "".
func findCorpus() string {
	for _, p := range []string{"../../cfn_schemas", "cfn_schemas"} {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
	}
	return ""
}

func corpusFiles(t *testing.T) (string, []string) {
	t.Helper()
	dir := findCorpus()
	if dir == "" {
		t.Skip("cfn_schemas/ corpus not present; skipping real-schema tests")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("cfn_schemas/ is empty")
	}
	return dir, files
}

// TestCreateHelpers_RealSchemas runs every real schema through the full create
// pipeline and asserts the invariants that must hold universally.
func TestCreateHelpers_RealSchemas(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the schema corpus in -short")
	}
	_, files := corpusFiles(t)

	var parsed, validated, compiledOK int
	var badYAML, leakedReadOnly, readOnlyNotInProps, missingCreateOnly []string

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		schema := string(raw)
		name := filepath.Base(f)

		// 1. Parse must never panic. (A schema with no parseable properties is fine;
		//    ParseSchemaForCreate returns ok=false and the create flow falls back to
		//    a free-form skeleton.)
		cs, ok := ParseSchemaForCreate(schema)
		if !ok {
			continue
		}
		parsed++

		// readOnly names should reference declared properties.
		for _, ro := range cs.ReadOnly {
			if _, known := cs.Properties[ro]; !known {
				readOnlyNotInProps = append(readOnlyNotInProps, name+":"+ro)
			}
		}

		// 2. Skeleton must never panic and must be valid YAML.
		skeleton := BuildCreateSkeleton(cs)
		var doc any
		if err := yaml.Unmarshal([]byte(skeleton), &doc); err != nil {
			badYAML = append(badYAML, name+": "+err.Error())
			continue
		}

		// 3. The skeleton's ACTIVE (uncommented) keys must exclude read-only props
		//    and include every create-only property that isn't read-only.
		if m, isMap := doc.(map[string]any); isMap {
			roSet := setOf(cs.ReadOnly)
			for k := range m {
				if roSet[k] {
					leakedReadOnly = append(leakedReadOnly, name+":"+k)
				}
			}
			for _, co := range cs.CreateOnly {
				if roSet[co] {
					continue // read-only wins (a property listed in both)
				}
				if _, declared := cs.Properties[co]; !declared {
					continue // createOnly pointer to an undeclared property — nothing to emit
				}
				if _, present := m[co]; !present {
					missingCreateOnly = append(missingCreateOnly, name+":"+co)
				}
			}
		}

		// 4. Validation must never panic. The skeleton uses placeholder values that
		//    may legitimately fail schema validation (e.g. an empty string where a
		//    pattern/enum is required), so the result is intentionally ignored — we
		//    only assert it returns rather than crashing. compiledOK counts schemas
		//    the JSON-schema compiler accepted (a positive validation ran).
		if _, verr := ValidateCreate(skeleton, schema, cs); verr == nil || strings.Contains(verr.Error(), "schema validation failed") {
			compiledOK++
		}
		validated++
	}

	t.Logf("corpus: %d files, %d parsed, %d validated, %d reached schema-validation",
		len(files), parsed, validated, compiledOK)

	if len(badYAML) > 0 {
		t.Errorf("%d skeletons were not valid YAML, e.g.:\n  %s", len(badYAML), strings.Join(first(badYAML, 5), "\n  "))
	}
	if len(leakedReadOnly) > 0 {
		t.Errorf("%d skeletons included a read-only property as an active key, e.g.:\n  %s", len(leakedReadOnly), strings.Join(first(leakedReadOnly, 5), "\n  "))
	}
	if len(missingCreateOnly) > 0 {
		t.Errorf("%d create-only properties were not surfaced as active keys, e.g.:\n  %s", len(missingCreateOnly), strings.Join(first(missingCreateOnly, 5), "\n  "))
	}
	// readOnly-not-in-properties is a data observation, not a code defect — log only.
	if len(readOnlyNotInProps) > 0 {
		t.Logf("note: %d readOnly pointers reference an undeclared top-level property (e.g. %s)",
			len(readOnlyNotInProps), strings.Join(first(readOnlyNotInProps, 3), ", "))
	}

	// Sanity: the corpus should have parsed the vast majority (it's all real schemas).
	if parsed < len(files)*9/10 {
		t.Errorf("only %d/%d schemas parsed; expected ~all", parsed, len(files))
	}
}

// TestValidateCreate_RealS3Schema is a positive/negative validation pass against a
// known real schema, proving the JSON-schema integration (not just the toy
// fixtures) accepts a valid document and rejects a type-mismatched one.
func TestValidateCreate_RealS3Schema(t *testing.T) {
	dir := findCorpus()
	if dir == "" {
		t.Skip("cfn_schemas/ corpus not present")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "AWS__S3__Bucket_schema.json"))
	if err != nil {
		t.Skip("AWS__S3__Bucket_schema.json not in corpus")
	}
	schema := string(raw)
	cs, ok := ParseSchemaForCreate(schema)
	if !ok {
		t.Fatal("S3 Bucket schema did not parse")
	}

	// Valid: BucketName is an optional string (no required props on S3 Bucket).
	if ds, err := ValidateCreate("BucketName: my-bucket\n", schema, cs); err != nil {
		t.Errorf("valid S3 document rejected: %v", err)
	} else if !strings.Contains(ds, "my-bucket") {
		t.Errorf("desiredState missing content: %q", ds)
	}

	// Invalid (schema): BucketName must be a string.
	if _, err := ValidateCreate("BucketName: 123\n", schema, cs); err == nil {
		t.Error("a non-string BucketName should fail schema validation")
	} else if !strings.Contains(err.Error(), "schema validation failed") {
		t.Errorf("expected a schema-validation error, got: %v", err)
	}

	// Invalid (CFN): Arn is read-only on S3 Bucket.
	if _, err := ValidateCreate("Arn: arn:aws:s3:::x\n", schema, cs); err == nil {
		t.Error("setting the read-only Arn should be rejected")
	}
}

func first[T any](s []T, n int) []T {
	if len(s) < n {
		return s
	}
	return s[:n]
}
