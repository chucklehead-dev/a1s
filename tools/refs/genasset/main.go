// Command genasset generates internal/refs/catalog.json: the embedded
// related-resource catalog. It joins the vendored a2s reference catalog
// (tools/refs/data/reference_catalog_in_registry.json) with the authoritative
// relationshipRef targetPaths (tools/refs/data/relationship_refs.json) and the
// target types' primaryIdentifier from the vendored CloudFormation schemas
// (cfn_schemas/), computing one jumpable flag per reference:
//
//   - authoritative targetPath == the target's single primaryIdentifier path
//     -> jumpable;
//   - no targetPath known: the source property's leaf-name identifier kind
//     (Arn/Id/Name suffix) matches the primaryIdentifier leaf's kind ->
//     presumed jumpable with targetPath set to the primaryIdentifier;
//   - anything else (kind mismatch, compound primaryIdentifier) -> secondary
//     key, not jumpable.
//
// Run from the repo root: go run ./tools/refs/genasset
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	catalogIn  = "tools/refs/data/reference_catalog_in_registry.json"
	relRefsIn  = "tools/refs/data/relationship_refs.json"
	schemasDir = "cfn_schemas"
	assetOut   = "internal/refs/catalog.json"
)

// ref mirrors refs.Ref (internal/refs); kept local so the generator stays a
// plain main package without importing the package it generates data for.
type ref struct {
	Path       string `json:"path"`
	Target     string `json:"target"`
	TargetPath string `json:"targetPath,omitempty"`
	Jumpable   bool   `json:"jumpable,omitempty"`
}

type relRef struct {
	Path       string `json:"path"`
	Target     string `json:"target"`
	TargetPath string `json:"targetPath"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	var catalog map[string]map[string]string
	if err := readJSON(catalogIn, &catalog); err != nil {
		return err
	}
	var relRefs map[string][]relRef
	if err := readJSON(relRefsIn, &relRefs); err != nil {
		return err
	}
	primary, err := loadPrimaryIdentifiers(schemasDir)
	if err != nil {
		return err
	}

	authoritative := make(map[[2]string]string, len(relRefs))
	for source, list := range relRefs {
		for _, r := range list {
			authoritative[[2]string{source, r.Path}] = r.TargetPath
		}
	}

	out := make(map[string][]ref, len(catalog))
	var total, jumpable int
	for source, props := range catalog {
		entries := make([]ref, 0, len(props))
		for propKey, target := range props {
			path := "/properties/" + propKey
			entries = append(entries, resolveRef(path, target, authoritative[[2]string{source, path}], primary[target]))
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
		out[source] = entries
		total += len(entries)
		for _, e := range entries {
			if e.Jumpable {
				jumpable++
			}
		}
	}

	data, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(assetOut, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s: %d source types, %d references, %d jumpable\n", assetOut, len(out), total, jumpable)
	return nil
}

// resolveRef computes one catalog entry. primaryID is the target type's
// primaryIdentifier path list (nil when the schema is missing).
func resolveRef(path, target, authTargetPath string, primaryID []string) ref {
	r := ref{Path: path, Target: target}
	if len(primaryID) != 1 {
		// Unknown schema or compound primary identifier: a single property
		// value cannot satisfy a CloudControl GetResource call.
		r.TargetPath = authTargetPath
		return r
	}
	prim := primaryID[0]
	if authTargetPath != "" {
		r.TargetPath = authTargetPath
		r.Jumpable = authTargetPath == prim
		return r
	}
	if k := identifierKind(leafName(path)); k != "" && k == identifierKind(leafName(prim)) {
		r.TargetPath = prim // presumed: leaf-name kind matches the primary identifier's kind
		r.Jumpable = true
	}
	return r
}

func leafName(path string) string {
	segs := strings.Split(path, "/")
	return segs[len(segs)-1]
}

// identifierKind classifies a property leaf name by its identifier-value
// suffix: "arn", "id", "name", or "" when the name carries no such suffix.
func identifierKind(leaf string) string {
	l := strings.ToLower(leaf)
	for _, s := range []struct{ suffix, kind string }{
		{"arns", "arn"}, {"arn", "arn"},
		{"ids", "id"}, {"id", "id"},
		{"names", "name"}, {"name", "name"},
	} {
		if strings.HasSuffix(l, s.suffix) {
			return s.kind
		}
	}
	return ""
}

// loadPrimaryIdentifiers maps type name -> primaryIdentifier paths from the
// vendored raw schema files.
func loadPrimaryIdentifiers(dir string) (map[string][]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var doc struct {
			TypeName          string   `json:"typeName"`
			PrimaryIdentifier []string `json:"primaryIdentifier"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue // non-schema JSON; skip
		}
		if doc.TypeName != "" && len(doc.PrimaryIdentifier) > 0 {
			out[doc.TypeName] = doc.PrimaryIdentifier
		}
	}
	return out, nil
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
