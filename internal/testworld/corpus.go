package testworld

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type CorpusOptions struct {
	Dir string
}

func DefaultCorpusDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "cfn_schemas")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("could not find cfn_schemas from working directory")
}

func LoadCorpus(opts CorpusOptions) ([]CorpusType, error) {
	dir := opts.Dir
	if dir == "" {
		var err error
		dir, err = DefaultCorpusDir()
		if err != nil {
			return nil, err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]CorpusType, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var doc CorpusType
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue
		}
		if doc.TypeName == "" {
			doc.TypeName = typeNameFromFile(entry.Name())
		}
		doc.Schema = append(json.RawMessage(nil), bytes.TrimSpace(raw)...)
		doc.SourceFile = entry.Name()
		doc.ProvisioningType = firstNonEmpty(doc.ProvisioningType, "FULLY_MUTABLE")
		if safeForBombadil(doc) {
			out = append(out, doc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TypeName < out[j].TypeName })
	if len(out) == 0 {
		return nil, fmt.Errorf("no Bombadil-safe CloudFormation schemas found in %s", dir)
	}
	return out, nil
}

func safeForBombadil(doc CorpusType) bool {
	if doc.TypeName == "" || len(doc.Schema) == 0 {
		return false
	}
	if len(doc.Schema) > 90_000 {
		return false
	}
	if len(doc.Properties) < 2 || len(doc.Properties) > 28 {
		return false
	}
	if len(doc.PrimaryIdentifier) != 1 || !strings.HasPrefix(doc.PrimaryIdentifier[0], "/properties/") {
		return false
	}
	id := primaryIdentifierName(doc)
	if id == "" {
		return false
	}
	if _, ok := doc.Properties[id]; !ok {
		return false
	}
	if !hasHandler(doc, "read") || !hasHandler(doc, "list") {
		return false
	}
	if strings.Count(string(doc.Schema), `"$ref"`) > 35 {
		return false
	}
	return true
}

func hasHandler(doc CorpusType, name string) bool {
	if len(doc.Handlers) == 0 {
		return true
	}
	_, ok := doc.Handlers[name]
	return ok
}

func primaryIdentifierName(doc CorpusType) string {
	if len(doc.PrimaryIdentifier) == 0 {
		return "Identifier"
	}
	return strings.TrimPrefix(doc.PrimaryIdentifier[0], "/properties/")
}

func typeNameFromFile(name string) string {
	name = strings.TrimSuffix(name, "_schema.json")
	name = strings.TrimSuffix(name, ".json")
	return strings.ReplaceAll(name, "__", "::")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
