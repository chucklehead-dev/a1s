package props

// Render-time expansion of embedded IAM policy documents. Resource properties
// frequently carry policy documents (IAM Role AssumeRolePolicyDocument,
// ManagedPolicy PolicyDocument, S3/SQS/SNS resource policies) as URL-encoded
// and/or minified JSON STRINGS, which the plain YAML render shows as one
// opaque line. PropertiesToDisplayYAML expands such strings into indented
// blocks for the detail/peek views ONLY: the raw Properties JSON in the fetch
// cache — what edit seeds, exports, and peek chaining consume — is never
// reshaped.

import (
	"encoding/json"
	"net/url"

	"gopkg.in/yaml.v3"
)

// PropertiesToDisplayYAML converts a CloudControl Properties JSON string into
// YAML for the detail and peek views, expanding embedded IAM policy documents
// (see decodePolicyDocument for the conservative match rule) into nested YAML
// blocks. On parse/encode failure it falls back to the raw text, exactly like
// PropertiesToYAML. This is a RENDER-TIME transform: callers must keep feeding
// the untransformed JSON to save/export/edit paths.
func PropertiesToDisplayYAML(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	v = expandPolicyStrings(v)
	b, err := yaml.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}

// expandPolicyStrings walks a decoded JSON value and replaces every string
// leaf that decodes to a policy document with the decoded document. The
// replacement is NOT walked again: the rendered block must mirror the parsed
// source policy exactly, so a string nested inside a policy stays a string.
func expandPolicyStrings(v any) any {
	switch t := v.(type) {
	case string:
		if doc, ok := decodePolicyDocument(t); ok {
			return doc
		}
		return t
	case map[string]any:
		for k, e := range t {
			t[k] = expandPolicyStrings(e)
		}
		return t
	case []any:
		for i, e := range t {
			t[i] = expandPolicyStrings(e)
		}
		return t
	default:
		return v
	}
}

// policyDecodeRounds bounds the unwrap loop: IAM APIs percent-encode policy
// documents (sometimes twice through intermediate tooling), and a document
// can additionally arrive JSON-string-wrapped. Three rounds cover every
// observed stacking without risking pathological loops.
const policyDecodeRounds = 3

// decodePolicyDocument reports whether s embeds an IAM policy document and
// returns the decoded document. The match rule is deliberately conservative —
// a string is only treated as a policy when:
//
//   - JSON parsing fully succeeds (possibly after URL-decoding), AND
//   - the decoded value is a JSON object with a "Statement" member
//     (case-sensitive, per the policy grammar).
//
// Each unwrap round must make verifiable progress: url.PathUnescape must
// fully succeed (a malformed percent-escape disqualifies the string) and
// actually change the text. PathUnescape — not QueryUnescape — because policy
// encoding is RFC 3986 percent-encoding, where '+' is a literal plus.
// Anything that fails any step renders unchanged.
func decodePolicyDocument(s string) (map[string]any, bool) {
	cur := s
	for range policyDecodeRounds {
		var v any
		if err := json.Unmarshal([]byte(cur), &v); err == nil {
			switch t := v.(type) {
			case map[string]any:
				if _, ok := t["Statement"]; ok {
					return t, true
				}
				return nil, false // valid JSON object, but not policy-shaped
			case string:
				cur = t // JSON-string wrapper: unwrap and retry
				continue
			default:
				return nil, false // valid JSON, wrong shape (array/number/…)
			}
		}
		un, err := url.PathUnescape(cur)
		if err != nil || un == cur {
			return nil, false
		}
		cur = un
	}
	return nil, false
}
