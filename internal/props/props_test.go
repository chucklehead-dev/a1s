package props

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// ptr is a tiny helper for the *string arg of ParsePropsKeys.
func ptr(s string) *string { return &s }

// TestParsePropsKeys exercises the case-insensitive, recursive lookup that backs
// the Arn (and other column) extraction — top level, nested objects, and
// arrays-of-objects — plus the miss / malformed / nil paths.
func TestParsePropsKeys(t *testing.T) {
	tests := []struct {
		name string
		raw  *string
		keys []string
		want map[string]string
	}{
		{
			name: "top-level case-insensitive hit",
			raw:  ptr(`{"arn":"a1","BucketName":"b"}`),
			keys: []string{"Arn", "BucketName"},
			want: map[string]string{"Arn": "a1", "BucketName": "b"},
		},
		{
			name: "nested-object hit",
			raw:  ptr(`{"Metadata":{"arn":"nested"}}`),
			keys: []string{"Arn"},
			want: map[string]string{"Arn": "nested"},
		},
		{
			name: "array-of-objects hit",
			raw:  ptr(`{"Items":[{"Other":1},{"Arn":"in-array"}]}`),
			keys: []string{"Arn"},
			want: map[string]string{"Arn": "in-array"},
		},
		{
			name: "missing key absent from map (zero value on access)",
			raw:  ptr(`{"Foo":"bar"}`),
			keys: []string{"Arn"},
			want: map[string]string{},
		},
		{
			name: "non-object JSON yields empty map",
			raw:  ptr(`"just a string"`),
			keys: []string{"Arn"},
			want: map[string]string{},
		},
		{
			name: "malformed JSON yields empty map",
			raw:  ptr(`{not json`),
			keys: []string{"Arn"},
			want: map[string]string{},
		},
		{
			name: "nil raw yields empty map",
			raw:  nil,
			keys: []string{"Arn"},
			want: map[string]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParsePropsKeys(tt.raw, tt.keys)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParsePropsKeys() = %#v, want %#v", got, tt.want)
			}
			// Missing keys must read back as "" via map zero value.
			if _, ok := tt.want["Arn"]; !ok && got["Arn"] != "" {
				t.Errorf("missing Arn should read as empty, got %q", got["Arn"])
			}
		})
	}
}

// TestTagValues exercises tag extraction across both CloudFormation tag
// shapes (list of {Key,Value} objects, plain map), the case-insensitive Tags
// property lookup, the case-sensitive tag keys, and the miss paths.
func TestTagValues(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want map[string]string
	}{
		{
			name: "list form",
			raw:  `{"BucketName":"b","Tags":[{"Key":"Team","Value":"core"},{"Key":"Env","Value":"prod"}]}`,
			want: map[string]string{"Team": "core", "Env": "prod"},
		},
		{
			name: "map form",
			raw:  `{"Tags":{"Team":"core","Env":"prod"}}`,
			want: map[string]string{"Team": "core", "Env": "prod"},
		},
		{
			name: "lowercase tags property and field names",
			raw:  `{"tags":[{"key":"Team","value":"core"}]}`,
			want: map[string]string{"Team": "core"},
		},
		{
			name: "nested tags property",
			raw:  `{"Spec":{"Tags":[{"Key":"Team","Value":"core"}]}}`,
			want: map[string]string{"Team": "core"},
		},
		{
			name: "tag keys stay case-sensitive",
			raw:  `{"Tags":[{"Key":"team","Value":"lower"},{"Key":"Team","Value":"upper"}]}`,
			want: map[string]string{"team": "lower", "Team": "upper"},
		},
		{
			name: "non-string values render as cells",
			raw:  `{"Tags":{"Count":3,"On":true}}`,
			want: map[string]string{"Count": "3", "On": "true"},
		},
		{
			name: "value-less list entries default empty",
			raw:  `{"Tags":[{"Key":"Team"}]}`,
			want: map[string]string{"Team": ""},
		},
		{name: "no tags property", raw: `{"BucketName":"b"}`, want: nil},
		{name: "scalar tags property", raw: `{"Tags":"nope"}`, want: nil},
		{name: "empty list", raw: `{"Tags":[]}`, want: nil},
		{name: "malformed json", raw: `{not json`, want: nil},
		{name: "empty raw", raw: ``, want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := TagValues(tc.raw); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("TagValues(%q) = %#v, want %#v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestScalarString(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"string", "hello", "hello"},
		{"whole float renders as int", float64(42), "42"},
		{"fractional float", 3.5, "3.5"},
		{"bool", true, "true"},
		{"nil", nil, ""},
		{"object marshals to JSON", map[string]any{"k": "v"}, `{"k":"v"}`},
		{"array marshals to JSON", []any{"a", "b"}, `["a","b"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scalarString(tt.in); got != tt.want {
				t.Errorf("scalarString(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestPropertiesToYAML(t *testing.T) {
	t.Run("valid JSON converts to YAML", func(t *testing.T) {
		got := PropertiesToYAML(`{"BucketName":"b","Count":2}`)
		if !strings.Contains(got, "BucketName: b") || !strings.Contains(got, "Count: 2") {
			t.Errorf("unexpected YAML:\n%s", got)
		}
	})
	t.Run("invalid JSON falls back to raw", func(t *testing.T) {
		raw := `not: valid: json: {`
		if got := PropertiesToYAML(raw); got != raw {
			t.Errorf("expected raw fallback %q, got %q", raw, got)
		}
	})
}

func TestTopLevelKeys(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{"object keys", `{"B":1,"A":2,"C":3}`, []string{"A", "B", "C"}},
		{"non-object (array) yields nil", `[1,2,3]`, nil},
		{"non-object (scalar) yields nil", `"x"`, nil},
		{"malformed yields nil", `{nope`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TopLevelKeys(tt.raw)
			sort.Strings(got) // map iteration order is non-deterministic
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("TopLevelKeys(%q) = %#v, want %#v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestParseSchemaProperties(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		want   []string
	}{
		{
			name: "valid schema -> sorted top-level keys",
			schema: `{
				"typeName": "AWS::S3::Bucket",
				"properties": {
					"BucketName": {"type": "string"},
					"Arn": {"type": "string"},
					"Tags": {"type": "array"}
				}
			}`,
			want: []string{"Arn", "BucketName", "Tags"},
		},
		{
			name:   "malformed JSON -> nil",
			schema: `{"properties": {`,
			want:   nil,
		},
		{
			name:   "no properties object -> nil",
			schema: `{"typeName": "AWS::Foo::Bar"}`,
			want:   nil,
		},
		{
			name:   "empty properties -> nil",
			schema: `{"properties": {}}`,
			want:   nil,
		},
		{
			name:   "empty string -> nil",
			schema: ``,
			want:   nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseSchemaProperties(tt.schema)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseSchemaProperties() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
