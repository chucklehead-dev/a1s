package props

// Render-time expansion of embedded structured documents. Resource properties
// frequently carry structured documents (IAM policies, SFN definitions,
// EventBridge patterns, CloudWatch dashboard bodies) as URL-encoded and/or
// minified JSON STRINGS, which the plain YAML render shows as one opaque line.
// PropertiesToDisplayYAML expands such strings into indented blocks for the
// detail/peek views ONLY: the raw Properties JSON in the fetch cache — what
// edit seeds, exports, and peek chaining consume — is never reshaped.

import (
	"encoding/json"
	"net/url"

	"gopkg.in/yaml.v3"
)

// ShapeDetector reports whether a string leaf embeds a known structured
// document shape and returns the decoded value for render-time expansion.
// Export/edit/peek-chain NEVER see the expansion: the same invariant as the
// existing policy detector.
type ShapeDetector struct {
	// Name identifies the detector for documentation/debugging.
	Name string
	// Detect tries to decode s as the shape's document. It returns the decoded
	// map and true only when JSON parsing fully succeeds (possibly after
	// URL-decoding) AND the top-level discriminator keys match. False means
	// the string is not this shape and must be left unchanged.
	Detect func(s string) (map[string]any, bool)
}

// shapeDetectors is the ordered table of render-time document detectors. The
// first matching detector wins; strings that match no detector are left as-is.
// Each detector is deliberately conservative: full JSON parse required, keys
// matched case-sensitively per the relevant AWS grammar.
var shapeDetectors = []ShapeDetector{
	{
		// iam-policy: IAM policy document — object with a "Statement" member.
		// This is the original (v1.0) detector; behavior preserved exactly.
		Name:   "iam-policy",
		Detect: detectStatement,
	},
	{
		// sfn-definition: Step Functions state machine definition — object with
		// a "States" member (StartAt is typical but not required by the detector
		// to keep it conservative: States alone is the discriminator).
		Name:   "sfn-definition",
		Detect: detectStates,
	},
	{
		// eventbridge-pattern: EventBridge event pattern — conservative match on
		// at least one of the characteristic EventBridge pattern top-level keys
		// ("source", "detail-type", "detail", "resources", "account", "region").
		// Full JSON parse required; no additional structural assumptions beyond
		// the key presence — the pattern grammar allows arbitrary match arrays.
		Name:   "eventbridge-pattern",
		Detect: detectEventPattern,
	},
	{
		// cloudwatch-dashboard: CloudWatch dashboard body — object with a
		// "widgets" member (the documented root key of DashboardBody JSON).
		Name:   "cloudwatch-dashboard",
		Detect: detectDashboardBody,
	},
	{
		// apigw-openapi: API Gateway / OpenAPI document — object with a
		// "swagger" or "openapi" member (the documented root key of both
		// Swagger 2.x and OpenAPI 3.x documents embedded in APIGW resources).
		Name:   "apigw-openapi",
		Detect: detectOpenAPI,
	},
}

// PropertiesToDisplayYAML converts a CloudControl Properties JSON string into
// YAML for the detail and peek views, expanding any embedded structured
// documents (IAM policies, SFN definitions, EventBridge patterns, CloudWatch
// dashboard bodies, OpenAPI specs) into nested YAML blocks. On parse/encode
// failure it falls back to the raw text, exactly like PropertiesToYAML. This
// is a RENDER-TIME transform: callers must keep feeding the untransformed JSON
// to save/export/edit paths.
func PropertiesToDisplayYAML(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	v = expandKnownShapes(v)
	b, err := yaml.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}

// expandKnownShapes walks a decoded JSON value and replaces every string leaf
// that decodes to a known shape document with the decoded document. The
// replacement is NOT walked again: the rendered block must mirror the parsed
// source document exactly, so a string nested inside a shape stays a string.
func expandKnownShapes(v any) any {
	switch t := v.(type) {
	case string:
		for _, d := range shapeDetectors {
			if doc, ok := d.Detect(t); ok {
				return doc
			}
		}
		return t
	case map[string]any:
		for k, e := range t {
			t[k] = expandKnownShapes(e)
		}
		return t
	case []any:
		for i, e := range t {
			t[i] = expandKnownShapes(e)
		}
		return t
	default:
		return v
	}
}

// decodeRounds bounds the URL-unwrap loop: AWS APIs percent-encode embedded
// documents (sometimes twice through intermediate tooling), and a document can
// additionally arrive JSON-string-wrapped. Three rounds cover every observed
// stacking without risking pathological loops.
const decodeRounds = 3

// tryDecode attempts to parse s as a JSON object, with up to decodeRounds
// iterations of URL-unescaping + JSON-string-unwrapping. It returns the
// decoded map and true on success. The caller must apply its own discriminator
// key check on the returned map.
//
// Each unwrap round must make verifiable progress: url.PathUnescape must fully
// succeed (a malformed percent-escape disqualifies) and actually change the
// text. PathUnescape — not QueryUnescape — because AWS policy encoding is
// RFC 3986 percent-encoding, where '+' is a literal plus.
func tryDecode(s string) (map[string]any, bool) {
	cur := s
	for range decodeRounds {
		var v any
		if err := json.Unmarshal([]byte(cur), &v); err == nil {
			switch t := v.(type) {
			case map[string]any:
				return t, true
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

// detectStatement detects an IAM policy document: a JSON object with a
// "Statement" member (case-sensitive, per the IAM policy grammar).
//
// This is the original v1.0 detector, behavior preserved exactly.
func detectStatement(s string) (map[string]any, bool) {
	m, ok := tryDecode(s)
	if !ok {
		return nil, false
	}
	if _, hasStatement := m["Statement"]; hasStatement {
		return m, true
	}
	return nil, false
}

// detectStates detects a Step Functions state machine definition: a JSON
// object with a "States" member (case-sensitive, per the SFN definition
// grammar). StartAt is typical but not required by this conservative detector.
func detectStates(s string) (map[string]any, bool) {
	m, ok := tryDecode(s)
	if !ok {
		return nil, false
	}
	if _, hasStates := m["States"]; hasStates {
		return m, true
	}
	return nil, false
}

// eventPatternKeys are the characteristic top-level keys of an EventBridge
// event pattern (per the EventBridge grammar). At least one must be present.
var eventPatternKeys = []string{
	"source", "detail-type", "detail", "resources", "account", "region",
}

// detectEventPattern detects an EventBridge event pattern: a JSON object
// containing at least one of the characteristic EventBridge pattern keys
// (case-sensitive). The match is conservative — no structural assumption
// beyond key presence, because the pattern grammar allows any match-array
// values.
func detectEventPattern(s string) (map[string]any, bool) {
	m, ok := tryDecode(s)
	if !ok {
		return nil, false
	}
	for _, k := range eventPatternKeys {
		if _, has := m[k]; has {
			return m, true
		}
	}
	return nil, false
}

// detectDashboardBody detects a CloudWatch dashboard body: a JSON object with
// a "widgets" member (the documented root key of DashboardBody JSON per the
// CloudWatch PutDashboard grammar).
func detectDashboardBody(s string) (map[string]any, bool) {
	m, ok := tryDecode(s)
	if !ok {
		return nil, false
	}
	if _, hasWidgets := m["widgets"]; hasWidgets {
		return m, true
	}
	return nil, false
}

// detectOpenAPI detects an OpenAPI / Swagger document embedded in an API
// Gateway resource: a JSON object with a "swagger" (2.x) or "openapi" (3.x)
// member (case-sensitive, per the OpenAPI specification grammar).
func detectOpenAPI(s string) (map[string]any, bool) {
	m, ok := tryDecode(s)
	if !ok {
		return nil, false
	}
	if _, has := m["swagger"]; has {
		return m, true
	}
	if _, has := m["openapi"]; has {
		return m, true
	}
	return nil, false
}
