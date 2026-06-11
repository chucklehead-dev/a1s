package refs

// Property-based tests (hegel) for Extract: the invariants over randomized
// documents that the example tests in extract_test.go can miss — values are
// never empty, rows inherit target/jumpable verbatim from the catalog, scalar
// arrays fan out exactly, and extraction is deterministic.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"hegel.dev/go/hegel"
)

var propRefCatalog = []Ref{
	{Path: "/properties/SubnetId", Target: "AWS::EC2::Subnet", Jumpable: true},
	{Path: "/properties/SecurityGroupIds", Target: "AWS::EC2::SecurityGroup", Jumpable: true},
	{Path: "/properties/RoleArn", Target: "AWS::IAM::Role"},
	{Path: "/properties/Nested/KmsKeyId", Target: "AWS::KMS::Key", Jumpable: true},
	{Path: "/properties/Items/*/QueueUrl", Target: "AWS::SQS::Queue"},
}

var propValueGen = hegel.SampledFrom([]string{"", "v-1", "v-2", "arn:aws:x::1:y"})

// drawDoc builds a random properties document over the catalog's key shapes,
// plus noise keys the catalog must ignore.
func drawDoc(ht *hegel.T) map[string]any {
	doc := map[string]any{}
	if v := hegel.Draw(ht, propValueGen); v != "" || hegel.Draw(ht, hegel.Booleans()) {
		doc["SubnetId"] = v
	}
	n := hegel.Draw(ht, hegel.Integers(0, 4))
	groups := make([]any, 0, n)
	for i := 0; i < n; i++ {
		groups = append(groups, hegel.Draw(ht, propValueGen))
	}
	if len(groups) > 0 {
		doc["SecurityGroupIds"] = groups
	}
	if hegel.Draw(ht, hegel.Booleans()) {
		doc["RoleArn"] = hegel.Draw(ht, propValueGen)
	}
	if hegel.Draw(ht, hegel.Booleans()) {
		doc["Nested"] = map[string]any{"KmsKeyId": hegel.Draw(ht, propValueGen)}
	}
	ni := hegel.Draw(ht, hegel.Integers(0, 3))
	items := make([]any, 0, ni)
	for i := 0; i < ni; i++ {
		items = append(items, map[string]any{"QueueUrl": hegel.Draw(ht, propValueGen)})
	}
	if len(items) > 0 {
		doc["Items"] = items
	}
	doc["Noise"] = hegel.Draw(ht, propValueGen) // never catalogued
	return doc
}

func mustJSON(t *hegel.T, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// Property 1 — every emitted row is non-empty and inherits its catalog entry
// verbatim (populated / empty / secondary-key faithfulness).
func TestProp_ExtractRowsFaithfulToCatalog(t *testing.T) {
	byTarget := map[string]Ref{}
	for _, r := range propRefCatalog {
		byTarget[r.Target] = r
	}
	hegel.Test(t, func(ht *hegel.T) {
		doc := drawDoc(ht)
		rows := Extract(propRefCatalog, mustJSON(ht, doc))
		for _, row := range rows {
			if row.Value == "" {
				ht.Fatalf("empty value emitted: %+v", row)
			}
			ref, ok := byTarget[row.Target]
			if !ok {
				ht.Fatalf("row target %q not in catalog", row.Target)
			}
			if row.Jumpable != ref.Jumpable {
				ht.Fatalf("row %+v jumpable mismatch vs catalog %+v", row, ref)
			}
		}
	})
}

// Property 2 — scalar arrays fan out to exactly the non-empty elements, in
// order, with in-bounds indices.
func TestProp_ExtractArrayFanOut(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 6))
		groups := make([]any, 0, n)
		nonEmpty := []string{}
		for i := 0; i < n; i++ {
			v := hegel.Draw(ht, propValueGen)
			groups = append(groups, v)
			if v != "" {
				nonEmpty = append(nonEmpty, v)
			}
		}
		rows := Extract(propRefCatalog, mustJSON(ht, map[string]any{"SecurityGroupIds": groups}))
		if len(rows) != len(nonEmpty) {
			ht.Fatalf("fan-out emitted %d rows for %d non-empty elements", len(rows), len(nonEmpty))
		}
		for i, row := range rows {
			if row.Value != nonEmpty[i] {
				ht.Fatalf("row %d value %q, want %q (document order)", i, row.Value, nonEmpty[i])
			}
		}
	})
}

// Property 3 — extraction is deterministic, and a document with none of the
// catalogued keys yields no rows.
func TestProp_ExtractDeterministicAndNoiseFree(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		doc := drawDoc(ht)
		raw := mustJSON(ht, doc)
		a := Extract(propRefCatalog, raw)
		b := Extract(propRefCatalog, raw)
		if !reflect.DeepEqual(a, b) {
			ht.Fatalf("extraction not deterministic:\n%+v\n%+v", a, b)
		}
		noise := map[string]any{}
		for i := 0; i < hegel.Draw(ht, hegel.Integers(0, 5)); i++ {
			noise[fmt.Sprintf("Key%d", i)] = hegel.Draw(ht, propValueGen)
		}
		if rows := Extract(propRefCatalog, mustJSON(ht, noise)); len(rows) != 0 {
			ht.Fatalf("noise-only document emitted rows: %+v", rows)
		}
	})
}
