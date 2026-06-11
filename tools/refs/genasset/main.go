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
	Derive     string `json:"derive,omitempty"`
}

// deriveARNFinalSegment marks a reference whose ARN value embeds the target's
// primary identifier as the final resource segment (after the last '/' or
// ':'); mirrors refs.DeriveARNFinalSegment.
const deriveARNFinalSegment = "arn-final-segment"

// arnDerivableTargets is the curated allowlist for the arn-final-segment
// recipe: target types whose published ARN format provably carries the
// (single, Name/Id-shaped) primary identifier as the final resource segment,
// each verified manually against the AWS ARN documentation. Targets whose
// identifier may legally contain '/' or ':' (Logs::LogGroup,
// ECR::Repository, IoT::Thing, partner Events::EventBus), whose ARNs carry
// qualifiers (Lambda::Function aliases/versions), or whose Id-named primary
// identifier is itself the full ARN (SecretsManager::Secret,
// CertificateManager::Certificate) are deliberately NOT listed — when
// unsure, the reference stays a secondary key. See tools/refs/README.md.
var arnDerivableTargets = map[string]bool{
	// iam: "type/path/name" — the final segment excludes the path, exactly
	// like the Name-shaped primary identifier.
	"AWS::IAM::Role":            true,
	"AWS::IAM::User":            true,
	"AWS::IAM::Group":           true,
	"AWS::IAM::InstanceProfile": true,
	// "type/identifier" formats whose identifier charset excludes '/' and ':'.
	"AWS::KMS::Key":                         true, // key/<uuid>
	"AWS::S3::Bucket":                       true, // arn:aws:s3:::<name>
	"AWS::S3::AccessPoint":                  true, // accesspoint/<name>
	"AWS::Kinesis::Stream":                  true, // stream/<name>
	"AWS::KinesisFirehose::DeliveryStream":  true, // deliverystream/<name>
	"AWS::ResourceGroups::Group":            true, // group/<name>
	"AWS::SageMaker::StudioLifecycleConfig": true, // studio-lifecycle-config/<name>
	"AWS::EKS::Cluster":                     true, // cluster/<name>
	"AWS::ECS::Cluster":                     true, // cluster/<name>
	"AWS::DynamoDB::Table":                  true, // table/<name>
	"AWS::Cognito::UserPool":                true, // userpool/<region_id>
	"AWS::Wisdom::Assistant":                true, // assistant/<uuid>
	"AWS::NetworkManager::CoreNetwork":      true, // core-network/<id>
	"AWS::EC2::Subnet":                      true, // subnet/<subnet-...>
	"AWS::EC2::VPC":                         true, // vpc/<vpc-...>
	"AWS::EC2::SecurityGroup":               true, // security-group/<sg-...>
	"AWS::EC2::RouteTable":                  true, // route-table/<rtb-...>
	"AWS::EC2::NetworkInterface":            true, // network-interface/<eni-...>
	"AWS::EC2::TransitGateway":              true, // transit-gateway/<tgw-...>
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
	var total, jumpable, derived int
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
			if e.Derive != "" {
				derived++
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
	fmt.Printf("wrote %s: %d source types, %d references, %d jumpable (%d via arn derivation)\n",
		assetOut, len(out), total, jumpable, derived)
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
		return r
	}
	if arnDerivable(path, target, prim) {
		// The ARN value embeds the primary identifier as the final resource
		// segment: jumpable WITH derivation (the extractor applies the
		// recipe to each actual value; underivable values stay secondary).
		r.TargetPath = prim
		r.Jumpable = true
		r.Derive = deriveARNFinalSegment
	}
	return r
}

// arnDerivable grants the arn-final-segment recipe: the source property is
// ARN-valued, the target's single primary identifier is Name/Id-shaped (and
// not URL-shaped), and the target's ARN format is on the verified allowlist.
func arnDerivable(path, target, prim string) bool {
	if identifierKind(leafName(path)) != "arn" {
		return false
	}
	primLeaf := strings.ToLower(leafName(prim))
	if strings.Contains(primLeaf, "url") || strings.Contains(primLeaf, "uri") {
		return false
	}
	if k := identifierKind(leafName(prim)); k != "name" && k != "id" {
		return false
	}
	return arnDerivableTargets[target]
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
