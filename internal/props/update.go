package props

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wI2L/jsondiff"
	"gopkg.in/yaml.v3"
)

// ErrNoChanges signals that a validated update document is identical to the
// current state, so there is nothing to submit. ValidateUpdate returns it (rather
// than an empty patch) so the caller can cancel cleanly with a "no changes" notice
// instead of issuing a no-op UpdateResource.
var ErrNoChanges = errors.New("no changes to apply")

// BuildEditDocument renders the FULL current state of a resource as an editable
// YAML document for the update flow: every top-level property is emitted with its
// current value preserved, writable properties first (sorted), then read-only
// properties (sorted), each annotated with a trailing comment classifying it
// (create-only / read-only). The annotations are advisory comments; the values
// round-trip so closing the editor unchanged validates to "no changes". When the
// current state can't be parsed, or the schema couldn't classify properties, it
// falls back to plain YAML of the current state (PropertiesToYAML).
func BuildEditDocument(currentJSON string, s CreateSchema) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(currentJSON), &m); err != nil || len(m) == 0 {
		return PropertiesToYAML(currentJSON)
	}
	readOnly := setOf(s.ReadOnly)
	createOnly := setOf(s.CreateOnly)

	var writable, ro []string
	for name := range m {
		if readOnly[name] {
			ro = append(ro, name)
		} else {
			writable = append(writable, name)
		}
	}
	slices.Sort(writable)
	slices.Sort(ro)

	var b strings.Builder
	emit := func(name, tag string) {
		text, inline := marshalValueYAML(m[name])
		if inline {
			b.WriteString(name)
			b.WriteString(": ")
			b.WriteString(text)
			if tag != "" {
				b.WriteString("  # ")
				b.WriteString(tag)
			}
			b.WriteByte('\n')
			return
		}
		b.WriteString(name)
		b.WriteString(":")
		if tag != "" {
			b.WriteString("  # ")
			b.WriteString(tag)
		}
		b.WriteByte('\n')
		for _, line := range strings.Split(text, "\n") {
			b.WriteString("  ")
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	for _, name := range writable {
		tag := ""
		if createOnly[name] {
			tag = "create-only (changing requires replacement)"
		}
		emit(name, tag)
	}
	for _, name := range ro {
		emit(name, "read-only (do not edit)")
	}
	if b.Len() == 0 {
		return PropertiesToYAML(currentJSON)
	}
	return b.String()
}

// DiffOp classifies a line in a UnifiedDiff result.
type DiffOp int

const (
	DiffEqual  DiffOp = iota // unchanged context line (present in both)
	DiffDelete               // removed (present only in "before")
	DiffInsert               // added (present only in "after")
)

// DiffLine is one line of a unified diff: its operation and its text (without any
// +/-/space marker — the renderer adds that).
type DiffLine struct {
	Op   DiffOp
	Text string
}

// UnifiedDiff computes a line-level diff of before → after via a longest-common-
// subsequence walk, returning the lines in order (context, deletions, insertions
// interleaved as they occur) — the data a git-style ±/context renderer consumes.
// It is pure and presentation-free (no color/markers), so the caller owns
// rendering and width/height clamping. O(n·m) in line counts, which is fine for
// resource documents (tens to low-hundreds of lines).
func UnifiedDiff(before, after string) []DiffLine {
	a, b := splitLines(before), splitLines(after)
	m, n := len(a), len(b)
	if m == 0 && n == 0 {
		return nil
	}
	// lcs[i][j] = length of the LCS of a[i:] and b[j:].
	lcs := make([][]int, m+1)
	for i := range lcs {
		lcs[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var out []DiffLine
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case a[i] == b[j]:
			out = append(out, DiffLine{DiffEqual, a[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, DiffLine{DiffDelete, a[i]})
			i++
		default:
			out = append(out, DiffLine{DiffInsert, b[j]})
			j++
		}
	}
	for ; i < m; i++ {
		out = append(out, DiffLine{DiffDelete, a[i]})
	}
	for ; j < n; j++ {
		out = append(out, DiffLine{DiffInsert, b[j]})
	}
	return out
}

// splitLines splits s into lines, dropping a single trailing newline so a
// newline-terminated document doesn't yield a spurious empty final line. An empty
// string yields no lines.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

// ComputePatch returns the RFC-6902 JSON Patch document (as a JSON string) that
// transforms currentJSON into desiredJSON — the PatchDocument CloudControl's
// UpdateResource expects. An empty diff (the two states are equivalent) returns
// "", which the caller treats as "no changes". jsondiff's Operation marshaler
// emits a literal "value":null for a replace-to-null/zero, so the result is a
// well-formed patch even when a property is set to a falsy value.
func ComputePatch(currentJSON, desiredJSON string) (string, error) {
	patch, err := jsondiff.CompareJSON([]byte(currentJSON), []byte(desiredJSON))
	if err != nil {
		return "", err
	}
	if len(patch) == 0 {
		return "", nil
	}
	b, err := json.Marshal(patch)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// relaxSchemaForUpdate strips the top-level `required` and `additionalProperties`
// constraints from a CFN schema for the update-validation pass. Both are
// whole-document (completeness/closedness) rules that are wrong for a PATCH: the
// patch baseline is the live, already-valid resource, which (a) omits write-only
// required properties — GetResource never returns secrets like a DB master
// password, so enforcing `required` would block every edit of such a type — and
// (b) may carry a property the schema doesn't declare, which `additionalProperties:
// false` would reject. Per-property constraints (type/enum/pattern/min/max, nested
// shape) are preserved, so a user-introduced invalid VALUE is still caught; a
// user-introduced unknown top-level key is left to CloudControl to reject async
// (which reopens the editor). On any parse failure the schema is returned
// unchanged (validateAgainstSchema is itself lenient).
func relaxSchemaForUpdate(rawSchema string) string {
	if strings.TrimSpace(rawSchema) == "" {
		return rawSchema
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawSchema), &top); err != nil {
		return rawSchema
	}
	delete(top, "required")
	delete(top, "additionalProperties")
	out, err := json.Marshal(top)
	if err != nil {
		return rawSchema
	}
	return string(out)
}

// ValidateUpdate validates a user-edited YAML document against the resource type's
// schema and the current state, and returns the normalised desired-state JSON plus
// the RFC-6902 patch from current → desired. It rejects an empty/non-mapping
// document, forbids modifying read-only properties (changing one is always
// rejected by CloudControl, so catch it client-side), runs lenient JSON-schema
// validation with the whole-document `required`/`additionalProperties` rules
// relaxed (see relaxSchemaForUpdate — those are wrong for a patch whose baseline is
// the live state), and returns ErrNoChanges when the edit is a no-op.
func ValidateUpdate(yamlBody, currentJSON, rawSchema string, s CreateSchema) (desired, patch string, err error) {
	if strings.TrimSpace(yamlBody) == "" {
		return "", "", errors.New("resource document is empty")
	}
	var doc any
	if err := yaml.Unmarshal([]byte(yamlBody), &doc); err != nil {
		return "", "", fmt.Errorf("invalid YAML: %w", err)
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		return "", "", errors.New("resource document must be a mapping of properties")
	}
	desiredBytes, err := json.Marshal(obj)
	if err != nil {
		return "", "", fmt.Errorf("cannot encode document as JSON: %w", err)
	}
	// Read-only properties must remain exactly as they are in the current state:
	// adding, removing, or changing one is rejected by CloudControl, so reject it
	// here with a clear message. Compared through JSON so yaml.v3's int and JSON's
	// float64 for the same number compare equal.
	if len(s.ReadOnly) > 0 {
		var cur map[string]any
		_ = json.Unmarshal([]byte(currentJSON), &cur)
		for _, name := range s.ReadOnly {
			c, hasC := cur[name]
			d, hasD := obj[name]
			if hasC != hasD || (hasC && !jsonEqual(c, d)) {
				return "", "", fmt.Errorf("read-only property %q cannot be modified", name)
			}
		}
	}
	if err := validateAgainstSchema(relaxSchemaForUpdate(rawSchema), desiredBytes); err != nil {
		return "", "", err
	}
	patch, err = ComputePatch(currentJSON, string(desiredBytes))
	if err != nil {
		return "", "", fmt.Errorf("could not compute patch: %w", err)
	}
	if patch == "" {
		return "", "", ErrNoChanges
	}
	return string(desiredBytes), patch, nil
}

// jsonEqual reports whether two decoded JSON/YAML values are deeply equal,
// normalised through JSON marshalling so numeric type differences (yaml.v3's int
// vs JSON's float64) and map key ordering don't produce false inequalities.
func jsonEqual(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(ab) == string(bb)
}
