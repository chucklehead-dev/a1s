package mutate

// Tag patch construction for the bulk tag editor: one RFC 6902 patch per row,
// built against the row's FRESH current-state JSON (fetched per target at
// launch, like the edit flow — list rows are sparse and often omit Tags).
//
// Both CloudFormation Tags shapes are handled, shape-preservingly:
//   - the [{"Key":..,"Value":..}] list: set replaces the matching element's
//     value field in place or appends a canonical {Key,Value} element; remove
//     drops matching elements by index (descending, so indices stay valid).
//   - the plain {"Key":"Value"} map: set replaces/adds the member; remove
//     drops it.
//
// A resource with NO Tags property gets one created in the canonical list
// shape on set (the dominant CloudFormation convention). Only the TOP-LEVEL
// Tags member is patched (located case-insensitively, addressed by its actual
// name); nested tags are a display-only concern (props.TagValues). An empty
// patch ("") means the row already satisfies the spec — the batch counts it
// done without calling UpdateResource, which makes set idempotent.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// TagSpec is the bulk tag edit the operator chose in the tag editor form:
// set (add-or-update) Key to Value, or remove Key. Value is ignored for
// remove.
type TagSpec struct {
	Remove bool
	Key    string
	Value  string
}

// Describe renders the spec for statuses and the confirm screen.
func (s TagSpec) Describe() string {
	if s.Remove {
		return fmt.Sprintf("remove tag %q", s.Key)
	}
	return fmt.Sprintf("set tag %q = %q", s.Key, s.Value)
}

// patchOp is one RFC 6902 operation; Value is omitted for remove.
type patchOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value,omitempty"`
}

// BuildTagPatch builds the RFC 6902 patch document applying spec to the
// resource's current-state JSON. It returns "" when the state already
// satisfies the spec (nothing to submit), and an error when the current
// state cannot be parsed or its Tags property has an unsupported shape.
func BuildTagPatch(currentJSON string, spec TagSpec) (string, error) {
	if spec.Key == "" {
		return "", fmt.Errorf("tag key is required")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(currentJSON), &doc); err != nil {
		return "", fmt.Errorf("current state is not a JSON object: %w", err)
	}
	name, tags := topLevelTagsMember(doc)
	ops, err := tagPatchOps(name, tags, spec)
	if err != nil {
		return "", err
	}
	if len(ops) == 0 {
		return "", nil
	}
	out, err := json.Marshal(ops)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// tagPatchOps dispatches on the Tags member's shape. name is "" when the
// member is absent.
func tagPatchOps(name string, tags any, spec TagSpec) ([]patchOp, error) {
	switch shaped := tags.(type) {
	case nil:
		if spec.Remove {
			return nil, nil // nothing to remove from
		}
		path := "/" + escapePointer(nameOrDefault(name))
		return []patchOp{{Op: "add", Path: path, Value: []any{
			map[string]any{"Key": spec.Key, "Value": spec.Value},
		}}}, nil
	case []any:
		return listTagPatchOps(name, shaped, spec), nil
	case map[string]any:
		return mapTagPatchOps(name, shaped, spec), nil
	default:
		return nil, fmt.Errorf("Tags property has an unsupported shape (%T)", tags)
	}
}

// listTagPatchOps patches the [{"Key":..,"Value":..}] shape. Non-object
// elements are skipped, mirroring props.TagValues' leniency.
func listTagPatchOps(name string, tags []any, spec TagSpec) []patchOp {
	base := "/" + escapePointer(name)
	if spec.Remove {
		// All matches, descending so earlier removes don't shift later indices.
		var ops []patchOp
		for i := len(tags) - 1; i >= 0; i-- {
			if element, ok := tags[i].(map[string]any); ok && tagElementKey(element) == spec.Key {
				ops = append(ops, patchOp{Op: "remove", Path: fmt.Sprintf("%s/%d", base, i)})
			}
		}
		return ops
	}
	for i, raw := range tags {
		element, ok := raw.(map[string]any)
		if !ok || tagElementKey(element) != spec.Key {
			continue
		}
		valueName, current, hasValue := tagElementValue(element)
		if hasValue {
			if s, ok := current.(string); ok && s == spec.Value {
				return nil // already at the desired value
			}
			return []patchOp{{Op: "replace", Path: fmt.Sprintf("%s/%d/%s", base, i, escapePointer(valueName)), Value: spec.Value}}
		}
		return []patchOp{{Op: "add", Path: fmt.Sprintf("%s/%d/%s", base, i, escapePointer(valueName)), Value: spec.Value}}
	}
	return []patchOp{{Op: "add", Path: base + "/-", Value: map[string]any{"Key": spec.Key, "Value": spec.Value}}}
}

// mapTagPatchOps patches the plain {"Key":"Value"} shape.
func mapTagPatchOps(name string, tags map[string]any, spec TagSpec) []patchOp {
	path := "/" + escapePointer(name) + "/" + escapePointer(spec.Key)
	current, exists := tags[spec.Key]
	if spec.Remove {
		if !exists {
			return nil
		}
		return []patchOp{{Op: "remove", Path: path}}
	}
	if exists {
		if s, ok := current.(string); ok && s == spec.Value {
			return nil // already at the desired value
		}
		return []patchOp{{Op: "replace", Path: path, Value: spec.Value}}
	}
	return []patchOp{{Op: "add", Path: path, Value: spec.Value}}
}

// topLevelTagsMember locates the top-level Tags member case-insensitively,
// preferring the exact spelling, then the alphabetically first variant for
// determinism. Returns ("", nil) when absent; a null member reports its name
// with a nil value (set recreates it in place).
func topLevelTagsMember(doc map[string]any) (string, any) {
	if v, ok := doc["Tags"]; ok {
		return "Tags", v
	}
	var names []string
	for k := range doc {
		if strings.EqualFold(k, "Tags") {
			names = append(names, k)
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	sort.Strings(names)
	return names[0], doc[names[0]]
}

// tagElementKey reads a list element's tag key, locating the Key field
// case-insensitively (key VALUES match verbatim — AWS tag keys are
// case-sensitive).
func tagElementKey(element map[string]any) string {
	for k, v := range element {
		if strings.EqualFold(k, "key") {
			if s, ok := v.(string); ok {
				return s
			}
			b, _ := json.Marshal(v)
			return string(b)
		}
	}
	return ""
}

// tagElementValue reads a list element's value field name and current value;
// hasValue is false when the element carries no value member (the patch adds
// a canonical "Value" one).
func tagElementValue(element map[string]any) (string, any, bool) {
	for k, v := range element {
		if strings.EqualFold(k, "value") {
			return k, v, true
		}
	}
	return "Value", nil, false
}

// nameOrDefault is the member name a created Tags property uses.
func nameOrDefault(name string) string {
	if name == "" {
		return "Tags"
	}
	return name
}

// escapePointer applies RFC 6901 token escaping.
func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}
