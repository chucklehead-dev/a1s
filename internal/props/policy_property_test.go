package props

// Property-based tests (hegel) for the render-time policy-document expansion.
// The table-driven shape coverage lives with the consuming detail machinery in
// internal/app/browse (screen_detail_policy_test.go); these properties pin the
// general laws: expansion never loses or reorders Statement content versus the
// parsed source, and non-matching inputs render exactly like the plain YAML
// path. All assertions go through the exported API.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"hegel.dev/go/hegel"
)

// drawPolicyDocument draws a realistic IAM policy document: an optional
// Version and 1-3 statements, each with Effect, Action (string or list),
// Resource (string or list), and an optional Sid carrying a space (so the
// URL-encoding rounds exercise %20, the character real policies hit most).
func drawPolicyDocument(tc hegel.TestCase) map[string]any {
	actions := []string{"sts:AssumeRole", "s3:GetObject", "s3:PutObject", "sqs:SendMessage", "sns:Publish"}
	resources := []string{"*", "arn:aws:s3:::demo-bucket/*", "arn:aws:sqs:us-east-1:000000000000:demo-queue"}
	drawOneOrList := func(pool []string) any {
		v := pool[hegel.Draw(tc, hegel.Integers(0, len(pool)-1))]
		if hegel.Draw(tc, hegel.Booleans()) {
			return v
		}
		return []any{v, pool[hegel.Draw(tc, hegel.Integers(0, len(pool)-1))]}
	}
	n := hegel.Draw(tc, hegel.Integers(1, 3))
	stmts := make([]any, 0, n)
	for i := range n {
		stmt := map[string]any{
			"Effect":   []string{"Allow", "Deny"}[hegel.Draw(tc, hegel.Integers(0, 1))],
			"Action":   drawOneOrList(actions),
			"Resource": drawOneOrList(resources),
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			stmt["Sid"] = fmt.Sprintf("Generated Stmt %d", i)
		}
		stmts = append(stmts, stmt)
	}
	doc := map[string]any{"Statement": stmts}
	if hegel.Draw(tc, hegel.Booleans()) {
		doc["Version"] = "2012-10-17"
	}
	return doc
}

// rfc3986Escape percent-encodes every non-unreserved byte (RFC 3986), the
// encoding IAM applies to returned policy documents — spaces become %20,
// never '+'.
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

// encodePolicyVariant wraps a minified policy JSON in one of the embeddings
// seen in the wild: plain minified string, single or double URL-encoding, or
// a JSON-string wrapper (double JSON encoding).
func encodePolicyVariant(tc hegel.TestCase, minified string) string {
	switch hegel.Draw(tc, hegel.Integers(0, 3)) {
	case 0:
		return minified
	case 1:
		return rfc3986Escape(minified)
	case 2:
		return rfc3986Escape(rfc3986Escape(minified))
	default:
		b, _ := json.Marshal(minified)
		return string(b)
	}
}

// Property: for any generated policy document, embedded under any supported
// encoding stack, the display render expands it to a block that decodes back
// to EXACTLY the parsed source document — Statement content and order
// preserved, nothing lost, nothing invented.
func TestPolicyDisplayRoundTripProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		policy := drawPolicyDocument(ht)
		minified, err := json.Marshal(policy)
		if err != nil {
			ht.Fatalf("marshal policy: %v", err)
		}
		encoded := encodePolicyVariant(ht, string(minified))
		raw, err := json.Marshal(map[string]any{
			"RoleName":                 "demo-role",
			"AssumeRolePolicyDocument": encoded,
		})
		if err != nil {
			ht.Fatalf("marshal properties: %v", err)
		}

		out := PropertiesToDisplayYAML(string(raw))
		var rendered map[string]any
		if err := yaml.Unmarshal([]byte(out), &rendered); err != nil {
			ht.Fatalf("display output is not valid YAML: %v\nyaml:\n%s", err, out)
		}
		got, ok := rendered["AssumeRolePolicyDocument"].(map[string]any)
		if !ok {
			ht.Fatalf("policy not expanded to a mapping (encoded=%q):\n%s", encoded, out)
		}
		if !reflect.DeepEqual(normalizeJSON(got), normalizeJSON(policy)) {
			ht.Fatalf("expanded policy != parsed source:\n  source=%s\n  yaml:\n%s", minified, out)
		}
	})
}

// Property: inputs with no policy-shaped string render EXACTLY like the plain
// YAML path — the display variant is a no-op outside its match rule. The
// jsonValueGen alphabet caps strings at 8 runes, so no generated string can
// even spell "Statement", let alone qualify.
func TestPolicyDisplayNonMatchingUnchangedProperty(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		v := hegel.Draw(ht, jsonValueGen(3))
		raw, err := json.Marshal(v)
		if err != nil {
			ht.Fatalf("json.Marshal(%#v): %v", v, err)
		}
		plain := PropertiesToYAML(string(raw))
		display := PropertiesToDisplayYAML(string(raw))
		if display != plain {
			ht.Fatalf("non-matching input changed by display render:\n  json=%s\n  plain:\n%s\n  display:\n%s", raw, plain, display)
		}

		// Non-JSON text falls back verbatim, like PropertiesToYAML.
		s := hegel.Draw(ht, hegel.Text().MaxSize(24).Alphabet(scalarAlpha))
		var probe any
		if json.Unmarshal([]byte(s), &probe) != nil {
			if out := PropertiesToDisplayYAML(s); out != s {
				ht.Fatalf("non-JSON input not returned unchanged:\n  in =%q\n  out=%q", s, out)
			}
		}
	})
}
