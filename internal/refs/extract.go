package refs

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Populated is one populated reference extracted from a resource's detail
// properties: a single referenced value, after array fan-out.
type Populated struct {
	// Field is the display path of the value within the properties document:
	// the catalog path minus its "/properties/" prefix, with "*" segments and
	// scalar-array leaves replaced by the concrete index ("[2]").
	Field string
	// Target is the referenced CloudFormation type name.
	Target string
	// Value is the referenced identifier value. For references carrying a
	// Derive recipe this is the DERIVED primary identifier (the value the
	// peek fetches), not the raw ARN.
	Value string
	// Jumpable mirrors the catalog entry (see Ref.Jumpable), demoted to
	// false when the entry's Derive recipe could not parse the actual value.
	Jumpable bool
	// TargetPath mirrors Ref.TargetPath: the JSON pointer of the Target
	// property this value identifies. For a non-jumpable (true secondary key)
	// row it names the field a list-scan fallback matches Value against in
	// each listed Target resource's Properties; empty when the catalog could
	// not pin the field (no scan is possible).
	TargetPath string
}

// SecondaryKeyField returns the leaf property name of a secondary-key
// reference (the final segment of TargetPath, minus its "/properties/"
// prefix) — the Properties field a list-scan matches Value against. ok=false
// when the row is jumpable (no scan needed) or carries no usable TargetPath.
func (p Populated) SecondaryKeyField() (string, bool) {
	if p.Jumpable || p.TargetPath == "" {
		return "", false
	}
	leaf := p.TargetPath
	if i := strings.LastIndexByte(leaf, '/'); i >= 0 {
		leaf = leaf[i+1:]
	}
	if leaf == "" {
		return "", false
	}
	return leaf, true
}

// Extract applies the catalogued references to one resource's raw Properties
// JSON and returns the populated rows in catalog order (array elements in
// document order). Missing paths, empty strings, and non-scalar leaves yield
// no rows; an empty or unparseable document yields nil.
//
// References carrying a Derive recipe resolve here, at extraction time: a
// derivable value yields a jumpable row whose Value IS the derived primary
// identifier; a value the recipe cannot parse keeps the raw value and is
// demoted to a secondary key.
func Extract(catalog []Ref, propertiesJSON string) []Populated {
	if len(catalog) == 0 || strings.TrimSpace(propertiesJSON) == "" {
		return nil
	}
	var root any
	if err := json.Unmarshal([]byte(propertiesJSON), &root); err != nil {
		return nil
	}
	var out []Populated
	for _, ref := range catalog {
		segs, ok := pathSegments(ref.Path)
		if !ok {
			continue
		}
		walkPath(root, segs, "", func(field, value string) {
			row := Populated{Field: field, Target: ref.Target, Value: value, Jumpable: ref.Jumpable, TargetPath: ref.TargetPath}
			if ref.Derive != "" {
				if derived, ok := DeriveIdentifier(ref.Derive, value); ok {
					row.Value = derived
				} else {
					row.Jumpable = false
				}
			}
			out = append(out, row)
		})
	}
	return out
}

// pathSegments splits a catalog path into its property segments, dropping the
// mandatory "/properties" prefix.
func pathSegments(path string) ([]string, bool) {
	const prefix = "/properties/"
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok || rest == "" {
		return nil, false
	}
	return strings.Split(rest, "/"), true
}

// walkPath descends node along segs, fanning out over arrays: a "*" segment
// iterates an array of objects; a leaf that resolves to an array of scalars
// emits one value per element. emit receives the concrete display field and
// the scalar value; empty values are skipped.
func walkPath(node any, segs []string, field string, emit func(field, value string)) {
	if len(segs) == 0 {
		emitLeaf(node, field, emit)
		return
	}
	seg, rest := segs[0], segs[1:]
	if seg == "*" {
		arr, ok := node.([]any)
		if !ok {
			return
		}
		for i, el := range arr {
			walkPath(el, rest, fmt.Sprintf("%s[%d]", field, i), emit)
		}
		return
	}
	obj, ok := node.(map[string]any)
	if !ok {
		return
	}
	child, ok := obj[seg]
	if !ok {
		return
	}
	next := seg
	if field != "" {
		next = field + "/" + seg
	}
	walkPath(child, rest, next, emit)
}

// emitLeaf emits a scalar leaf as one row and an array leaf as one row per
// scalar element. Objects, nested arrays, nulls, and empty strings are
// skipped: they are not usable identifier values.
func emitLeaf(node any, field string, emit func(field, value string)) {
	if arr, ok := node.([]any); ok {
		for i, el := range arr {
			if v, ok := scalarValue(el); ok {
				emit(fmt.Sprintf("%s[%d]", field, i), v)
			}
		}
		return
	}
	if v, ok := scalarValue(node); ok {
		emit(field, v)
	}
}

// scalarValue accepts only non-empty strings: CloudControl identifiers are
// strings, so numeric/bool leaves are not usable reference values.
func scalarValue(node any) (string, bool) {
	v, ok := node.(string)
	if !ok || v == "" {
		return "", false
	}
	return v, true
}
