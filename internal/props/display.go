package props

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseSchemaProperties extracts the top-level property names from a
// CloudFormation resource-type schema (a JSON string). It returns the names
// sorted for stable presentation, or nil if the schema can't be parsed or has
// no "properties" object. Initial support is top-level only; nested paths are
// future work.
func ParseSchemaProperties(schema string) []string {
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(schema), &doc); err != nil {
		return nil
	}
	if len(doc.Properties) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(doc.Properties))
}

// ParsePropsKeys decodes a CloudControl Properties JSON blob and extracts the
// given keys as display strings. The Properties field is a JSON string
// (sometimes with nested objects), so each key is looked up case-insensitively
// at the top level and, failing that, by a recursive search of nested objects.
// Missing keys yield "".
func ParsePropsKeys(raw *string, keys []string) map[string]string {
	out := make(map[string]string, len(keys))
	if raw == nil {
		return out
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(*raw), &m); err != nil {
		return out
	}
	for _, k := range keys {
		if v, ok := lookupKey(m, k); ok {
			out[k] = scalarString(v)
		}
	}
	return out
}

// TopLevelKeys returns the top-level object keys of a Properties JSON blob, or
// nil if it can't be parsed as an object. Used to derive observed columns when
// the CloudFormation schema is unavailable.
func TopLevelKeys(raw string) []string {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// lookupKey finds key (case-insensitively) in m, searching nested objects and
// arrays of objects if it isn't present at the top level. Returns the first
// match found in a breadth-first traversal.
func lookupKey(m map[string]any, key string) (any, bool) {
	// Top level, case-insensitive.
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	// Recurse into nested objects/arrays.
	for _, v := range m {
		switch t := v.(type) {
		case map[string]any:
			if found, ok := lookupKey(t, key); ok {
				return found, true
			}
		case []any:
			for _, e := range t {
				if em, ok := e.(map[string]any); ok {
					if found, ok := lookupKey(em, key); ok {
						return found, true
					}
				}
			}
		}
	}
	return nil, false
}

// scalarString renders a JSON value as a compact single-line cell value.
func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		// avoid trailing .0 for integers
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// TagValues extracts a resource's tags from a Properties JSON blob as a
// key->value map. Both CloudFormation tag shapes are handled: the
// [{"Key": "...", "Value": "..."}] list form and the {"Key": "Value"} map
// form. The Tags property itself is located case-insensitively (top level
// first, then nested, like ParsePropsKeys); tag KEYS are matched verbatim
// because AWS tag keys are case-sensitive. Returns nil when raw carries no
// parseable tags.
func TagValues(raw string) map[string]string {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil
	}
	v, ok := lookupKey(m, "Tags")
	if !ok {
		return nil
	}
	switch t := v.(type) {
	case []any:
		out := make(map[string]string, len(t))
		for _, e := range t {
			em, ok := e.(map[string]any)
			if !ok {
				continue
			}
			key, val := "", ""
			hasKey := false
			for k, ev := range em {
				switch {
				case strings.EqualFold(k, "key"):
					key, hasKey = scalarString(ev), true
				case strings.EqualFold(k, "value"):
					val = scalarString(ev)
				}
			}
			if hasKey && key != "" {
				out[key] = val
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case map[string]any:
		out := make(map[string]string, len(t))
		for k, ev := range t {
			out[k] = scalarString(ev)
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return nil
	}
}

// PropertiesToYAML converts a CloudControl Properties JSON string into YAML for
// the detail view. On parse/encode failure it falls back to the raw text.
func PropertiesToYAML(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	b, err := yaml.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}
