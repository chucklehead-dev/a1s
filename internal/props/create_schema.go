package props

import (
	"encoding/json"
	"slices"
	"strings"
)

// CreateSchema is the parsed subset of a CloudFormation resource-type schema
// (a draft-07 JSON Schema with CFN extensions) needed to build a create skeleton
// and validate a user-authored document. Only top-level properties are modelled;
// nested validation is delegated to the full JSON-schema pass in ValidateCreate.
type CreateSchema struct {
	Properties map[string]SchemaProp // top-level property name -> metadata
	Required   []string              // top-level required property names, sorted
	ReadOnly   []string              // top-level names from readOnlyProperties, sorted
	CreateOnly []string              // top-level names from createOnlyProperties, sorted
}

// SchemaProp is the create-relevant metadata for one top-level property. The
// constraint fields (Enum/Minimum/.../Pattern) feed the skeleton's editing hints;
// they are resolved one level through a local "$ref" into definitions when the
// property itself is a bare reference.
type SchemaProp struct {
	Type        string   // JSON-schema "type" (e.g. "string"); "" if absent/ambiguous
	Default     any      // schema "default" value; nil if absent
	Description string   // human description, if any (rendered as the lead hint)
	Enum        []any    // allowed values, if constrained
	Minimum     *float64 // numeric lower bound, if any
	Maximum     *float64 // numeric upper bound, if any
	MinLength   *int     // string min length, if any
	MaxLength   *int     // string max length, if any
	Pattern     string   // string regex pattern, if any
}

// ParseSchemaForCreate parses the create-relevant subset of a CFN resource-type
// schema. It returns (zero, false) when the schema can't be parsed or declares no
// properties. readOnlyProperties/createOnlyProperties are JSON pointers; only an
// EXACT top-level pointer ("/properties/Foo") classifies the whole property.
func ParseSchemaForCreate(schema string) (CreateSchema, bool) {
	var doc struct {
		Properties           map[string]json.RawMessage `json:"properties"`
		Definitions          map[string]json.RawMessage `json:"definitions"`
		Required             []string                   `json:"required"`
		ReadOnlyProperties   []string                   `json:"readOnlyProperties"`
		CreateOnlyProperties []string                   `json:"createOnlyProperties"`
	}
	if err := json.Unmarshal([]byte(schema), &doc); err != nil {
		return CreateSchema{}, false
	}
	if len(doc.Properties) == 0 {
		return CreateSchema{}, false
	}
	cs := CreateSchema{Properties: make(map[string]SchemaProp, len(doc.Properties))}
	for name, raw := range doc.Properties {
		cs.Properties[name] = parseProp(raw, doc.Definitions)
	}
	cs.Required = slices.Clone(doc.Required)
	slices.Sort(cs.Required)
	cs.ReadOnly = topLevelNames(doc.ReadOnlyProperties)
	cs.CreateOnly = topLevelNames(doc.CreateOnlyProperties)
	return cs, true
}

// rawProp is the raw JSON view of a property (or a definition it references).
// Type is kept raw because JSON-schema allows it to be a string or an array.
type rawProp struct {
	Type        json.RawMessage `json:"type"`
	Default     any             `json:"default"`
	Description string          `json:"description"`
	Enum        []any           `json:"enum"`
	Minimum     *float64        `json:"minimum"`
	Maximum     *float64        `json:"maximum"`
	MinLength   *int            `json:"minLength"`
	MaxLength   *int            `json:"maxLength"`
	Pattern     string          `json:"pattern"`
	Ref         string          `json:"$ref"`
}

func decodeRawProp(raw json.RawMessage) rawProp {
	var p rawProp
	_ = json.Unmarshal(raw, &p)
	return p
}

// fillFrom copies any field d defines that p left unset — the single-level "$ref"
// merge, where the property's own keywords win over the referenced definition's.
func (p rawProp) fillFrom(d rawProp) rawProp {
	if len(p.Type) == 0 {
		p.Type = d.Type
	}
	if p.Default == nil {
		p.Default = d.Default
	}
	if p.Description == "" {
		p.Description = d.Description
	}
	if p.Enum == nil {
		p.Enum = d.Enum
	}
	if p.Minimum == nil {
		p.Minimum = d.Minimum
	}
	if p.Maximum == nil {
		p.Maximum = d.Maximum
	}
	if p.MinLength == nil {
		p.MinLength = d.MinLength
	}
	if p.MaxLength == nil {
		p.MaxLength = d.MaxLength
	}
	if p.Pattern == "" {
		p.Pattern = d.Pattern
	}
	return p
}

// parseProp decodes one property, resolving a single-level local "$ref" into
// definitions so constraints declared on the referenced definition (commonly an
// enum or pattern) still feed the skeleton hints.
func parseProp(raw json.RawMessage, defs map[string]json.RawMessage) SchemaProp {
	p := decodeRawProp(raw)
	if strings.HasPrefix(p.Ref, "#/definitions/") && defs != nil {
		if draw, ok := defs[strings.TrimPrefix(p.Ref, "#/definitions/")]; ok {
			p = p.fillFrom(decodeRawProp(draw))
		}
	}
	return SchemaProp{
		Type:        schemaType(p.Type),
		Default:     p.Default,
		Description: p.Description,
		Enum:        p.Enum,
		Minimum:     p.Minimum,
		Maximum:     p.Maximum,
		MinLength:   p.MinLength,
		MaxLength:   p.MaxLength,
		Pattern:     p.Pattern,
	}
}

// topLevelNames reduces a list of "/properties/Foo[/...]" pointers to the sorted,
// deduped set of EXACT top-level property names (see topLevelPointer).
func topLevelNames(ptrs []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, ptr := range ptrs {
		if name, ok := topLevelPointer(ptr); ok && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// schemaType extracts a single JSON-schema type from the raw "type" value, which
// may be a string ("string") or an array (["string","null"]). The first non-null
// entry wins; "" when absent or unrecognisable.
func schemaType(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single
	}
	var multi []string
	if err := json.Unmarshal(raw, &multi); err == nil {
		for _, t := range multi {
			if t != "null" {
				return t
			}
		}
	}
	return ""
}

// topLevelPointer reports whether ptr is an EXACT top-level property pointer
// ("/properties/Foo") and returns the property name. A deeper pointer
// ("/properties/Foo/Bar") refers to a nested field only; the top-level property
// Foo is not itself classified (it stays writable / not whole-property read-only).
func topLevelPointer(ptr string) (string, bool) {
	parts := strings.Split(ptr, "/")
	if len(parts) == 3 && parts[1] == "properties" && parts[2] != "" {
		return parts[2], true
	}
	return "", false
}
