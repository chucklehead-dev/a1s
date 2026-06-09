package props

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

// ValidateCreate validates a user-authored YAML create document against the
// resource type's schema and returns the normalised JSON DesiredState on success.
// It rejects an empty document and a non-mapping root, runs full JSON-schema
// validation (lenient: a schema that can't be compiled is skipped rather than
// blocking), and applies CFN-aware checks the generic validator does not — no
// read-only properties, no unknown top-level properties, and every required
// property present. The JSON round-trip also normalises number types (yaml.v3
// yields int; JSON-schema + CloudControl expect JSON numbers).
func ValidateCreate(yamlBody, rawSchema string, s CreateSchema) (string, error) {
	if strings.TrimSpace(yamlBody) == "" {
		return "", errors.New("resource document is empty")
	}
	var doc any
	if err := yaml.Unmarshal([]byte(yamlBody), &doc); err != nil {
		return "", fmt.Errorf("invalid YAML: %w", err)
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		return "", errors.New("resource document must be a mapping of properties")
	}
	jsonBytes, err := json.Marshal(obj)
	if err != nil {
		return "", fmt.Errorf("cannot encode document as JSON: %w", err)
	}
	// CFN-aware checks (only when the schema's properties were parsed).
	if len(s.Properties) > 0 {
		readOnly := setOf(s.ReadOnly)
		for name := range obj {
			if readOnly[name] {
				return "", fmt.Errorf("property %q is read-only and cannot be set on create", name)
			}
			if _, known := s.Properties[name]; !known {
				return "", fmt.Errorf("unknown property %q", name)
			}
		}
		for _, name := range s.Required {
			if readOnly[name] {
				continue
			}
			if _, present := obj[name]; !present {
				return "", fmt.Errorf("missing required property %q", name)
			}
		}
	}
	if err := validateAgainstSchema(rawSchema, jsonBytes); err != nil {
		return "", err
	}
	return string(jsonBytes), nil
}

// validateAgainstSchema runs full JSON-schema validation of an instance (JSON
// bytes) against the raw CFN schema. It is deliberately lenient about the schema
// itself: an empty, unparseable, or uncompilable schema (a CFN dialect quirk)
// returns nil rather than blocking create — only an instance that the compiled
// schema rejects yields an error.
func validateAgainstSchema(rawSchema string, instanceJSON []byte) error {
	if strings.TrimSpace(rawSchema) == "" {
		return nil
	}
	schemaDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(rawSchema))
	if err != nil {
		return nil
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	if err := c.AddResource("a1s://schema", schemaDoc); err != nil {
		return nil
	}
	sch, err := c.Compile("a1s://schema")
	if err != nil {
		return nil
	}
	instance, err := jsonschema.UnmarshalJSON(strings.NewReader(string(instanceJSON)))
	if err != nil {
		return nil
	}
	if err := sch.Validate(instance); err != nil {
		return cleanSchemaError(err)
	}
	return nil
}

// cleanSchemaError trims the validator's noisy header line ("jsonschema
// validation failed with '<url>#'") so only the actionable per-location detail
// lines remain, and scrubs the internal schema URL.
func cleanSchemaError(err error) error {
	msg := strings.ReplaceAll(err.Error(), "a1s://schema", "")
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		if rest := strings.TrimSpace(msg[i+1:]); rest != "" {
			msg = rest
		}
	}
	return errors.New("schema validation failed:\n" + msg)
}
