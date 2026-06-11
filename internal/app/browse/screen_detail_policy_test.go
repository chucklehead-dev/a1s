package browse

// Table tests for the detail/peek render seam (ShowJSON / ShowJSONRef):
// embedded IAM policy documents expand into indented YAML blocks at render
// time, while everything outside the conservative match rule renders exactly
// like the plain YAML path — non-policy and malformed values stay one opaque
// line, the original string byte-for-byte inside it.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"

	"github.com/chucklehead-dev/a1s/internal/props"
)

// minified real-world policy shapes
const (
	assumeRolePolicy = `{"Version":"2012-10-17","Statement":[{"Sid":"Allow EC2 Assume","Effect":"Allow","Principal":{"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]}`
	bucketPolicy     = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":"*","Action":"s3:*","Resource":["arn:aws:s3:::demo-bucket","arn:aws:s3:::demo-bucket/*"],"Condition":{"Bool":{"aws:SecureTransport":"false"}}}]}`
)

// rfc3986Escape percent-encodes every non-unreserved byte, the encoding IAM
// applies to returned policy documents (spaces become %20, never '+').
func rfc3986Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// propsWithValue builds a Properties document embedding value as the string
// value of key (JSON-quoted), alongside a plain Name property.
func propsWithValue(t *testing.T, key, value string) string {
	t.Helper()
	quoted, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("quote value: %v", err)
	}
	return `{"Name":"demo","` + key + `":` + string(quoted) + `}`
}

func showJSON(t *testing.T, raw string) string {
	t.Helper()
	s := NewDetailScreen()
	s.ShowJSON("test-id", raw)
	if !s.Loaded() {
		t.Fatal("ShowJSON should mark the screen loaded")
	}
	return s.content
}

func TestDetailShowJSONExpandsPolicyDocuments(t *testing.T) {
	cases := []struct {
		name    string
		encoded string // string VALUE embedded under AssumeRolePolicyDocument
	}{
		{"url_encoded", rfc3986Escape(assumeRolePolicy)},
		{"minified_plain", assumeRolePolicy},
		{"double_url_encoded", rfc3986Escape(rfc3986Escape(assumeRolePolicy))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := propsWithValue(t, "AssumeRolePolicyDocument", tc.encoded)
			content := showJSON(t, raw)

			for _, want := range []string{"Statement:", "sts:AssumeRole", "ec2.amazonaws.com", "Allow EC2 Assume"} {
				if !strings.Contains(content, want) {
					t.Fatalf("expanded render missing %q:\n%s", want, content)
				}
			}
			if strings.Contains(content, "%7B") || strings.Contains(content, "%22") {
				t.Fatalf("render still carries URL-encoded text:\n%s", content)
			}
			// The expanded block round-trips to the parsed source policy.
			var rendered map[string]any
			if err := yaml.Unmarshal([]byte(content), &rendered); err != nil {
				t.Fatalf("rendered content is not YAML: %v\n%s", err, content)
			}
			if _, ok := rendered["AssumeRolePolicyDocument"].(map[string]any); !ok {
				t.Fatalf("policy did not expand to a mapping:\n%s", content)
			}
		})
	}
}

func TestDetailShowJSONExpandsResourcePolicy(t *testing.T) {
	raw := propsWithValue(t, "PolicyDocument", bucketPolicy)
	content := showJSON(t, raw)
	for _, want := range []string{"Statement:", "aws:SecureTransport", "arn:aws:s3:::demo-bucket/*"} {
		if !strings.Contains(content, want) {
			t.Fatalf("expanded render missing %q:\n%s", want, content)
		}
	}
}

func TestDetailShowJSONLeavesNonPolicyAlone(t *testing.T) {
	cases := []struct {
		name  string
		value string // string VALUE embedded under the Suspect property
	}{
		// Valid JSON object, but no Statement member: not a policy.
		{"json_without_statement", `{"Version":"2012-10-17","Rules":[{"Effect":"Allow"}]}`},
		// statement in the wrong case: the policy grammar is case-sensitive.
		{"lowercase_statement", `{"version":"2012-10-17","statement":[]}`},
		// Valid JSON, wrong shape (array, not object).
		{"json_array", `[{"Statement":[]}]`},
		// Truncated policy JSON: parse fails, no percent-escapes to unwind.
		{"truncated_json", assumeRolePolicy[:40]},
		// Malformed percent-escape: URL-decode must FULLY succeed.
		{"bad_percent_escape", `%7B%22Statement%22%3A%5`},
		// Encoded-looking text that unescapes to non-JSON garbage.
		{"unescapes_to_garbage", `%7Bnot-json%7D`},
		// Plain prose mentioning the magic key.
		{"prose", `This Statement is not a policy`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := propsWithValue(t, "Suspect", tc.value)
			content := showJSON(t, raw)

			// Identical to the untransformed render…
			if plain := props.PropertiesToYAML(raw); content != plain {
				t.Fatalf("non-policy value changed the render:\n--- plain ---\n%s\n--- display ---\n%s", plain, content)
			}
			// …and the value survives byte-for-byte through the YAML.
			var rendered map[string]any
			if err := yaml.Unmarshal([]byte(content), &rendered); err != nil {
				t.Fatalf("rendered content is not YAML: %v\n%s", err, content)
			}
			if got, _ := rendered["Suspect"].(string); got != tc.value {
				t.Fatalf("value not byte-faithful:\n  want %q\n  got  %q", tc.value, got)
			}
		})
	}
}

func TestDetailShowJSONMalformedPropertiesFallBackVerbatim(t *testing.T) {
	// The whole Properties blob failing to parse falls back to the raw text,
	// byte-for-byte — the PropertiesToYAML contract, unchanged.
	raw := `{"RoleName":"app-role","AssumeRolePolicyDocument":` // truncated
	if content := showJSON(t, raw); content != raw {
		t.Fatalf("malformed properties not returned verbatim:\n  want %q\n  got  %q", raw, content)
	}
}

func TestDetailSearchFindsExpandedPolicyText(t *testing.T) {
	// The `/` search runs over the rendered buffer, so it must hit DECODED
	// policy text that never appears in the raw encoded string.
	h := newDetailFakeHost()
	s := NewDetailScreen()
	s.SetSize(60, 12)
	s.ShowJSON("app-role", propsWithValue(t, "AssumeRolePolicyDocument", rfc3986Escape(assumeRolePolicy)))

	s.Update(h, tea.KeyPressMsg{Code: '/', Text: "/"})
	typeDetail(&s, h, "sts:AssumeRole")
	if got := s.SearchMatches(); got == 0 {
		t.Fatalf("search over expanded policy text found no matches; content:\n%s", s.content)
	}
}
