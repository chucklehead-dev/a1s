// gen-related-scenario generates a testworld RelationPair scenario for the
// related.tape VHS recording. It is a thin wrapper around testworld.Generate
// with RelationPair:true — equivalent to the internal gen-scenario tool but
// with that flag wired.
//
// Usage:
//
//	gen-related-scenario --seed N --out <dir>
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func main() {
	var seed int64
	var out string
	flag.Int64Var(&seed, "seed", 1, "deterministic scenario seed")
	flag.StringVar(&out, "out", "", "directory to materialize scenario files into")
	flag.Parse()

	if out == "" {
		fmt.Fprintln(os.Stderr, "--out is required")
		os.Exit(2)
	}

	corpusDir, err := writeSecondaryRelationCorpus()
	if err != nil {
		fmt.Fprintf(os.Stderr, "write relation corpus: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(corpusDir)

	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:                  seed,
		CorpusDir:             corpusDir,
		SecondaryRelationPair: true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate scenario: %v\n", err)
		os.Exit(1)
	}
	paginateType(&world, "AWS::IAM::Role", 1)
	if err := testworld.Materialize(out, world); err != nil {
		fmt.Fprintf(os.Stderr, "materialize scenario: %v\n", err)
		os.Exit(1)
	}
	summary := map[string]any{
		"out":          out,
		"seed":         world.Seed,
		"profile":      world.SwarmProfile,
		"activeType":   world.Oracle.ActiveType,
		"activeScope":  world.Oracle.ActiveScope,
		"resourceRows": len(world.Oracle.Identifiers),
		"relation":     world.Relation,
	}
	_ = json.NewEncoder(os.Stdout).Encode(summary)
}

func writeSecondaryRelationCorpus() (string, error) {
	dir, err := os.MkdirTemp("", "a1s-related-corpus-*")
	if err != nil {
		return "", err
	}
	schemas := map[string]string{
		"AWS__Redshift__Cluster_schema.json": `{
  "typeName": "AWS::Redshift::Cluster",
  "primaryIdentifier": ["/properties/ClusterName"],
  "handlers": {"list": {}, "read": {}},
  "properties": {
    "ClusterName": {"type": "string"},
    "IamRoles": {"type": "array", "items": {"type": "string"}},
    "NodeType": {"type": "string"}
  }
}`,
		"AWS__IAM__Role_schema.json": `{
  "typeName": "AWS::IAM::Role",
  "primaryIdentifier": ["/properties/RoleName"],
  "handlers": {"list": {}, "read": {}},
  "properties": {
    "RoleName": {"type": "string"},
    "Arn": {"type": "string"},
    "Path": {"type": "string"}
  }
}`,
	}
	for name, body := range schemas {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func paginateType(world *testworld.World, typeName string, pageSize int) {
	if pageSize <= 0 {
		return
	}
	var pages []testworld.ListPage
	for _, page := range world.ListResources {
		if page.TypeName != typeName {
			pages = append(pages, page)
			continue
		}
		if len(page.Resources) <= pageSize {
			pages = append(pages, page)
			continue
		}
		for start := 0; start < len(page.Resources); start += pageSize {
			end := min(start+pageSize, len(page.Resources))
			index := start / pageSize
			token := ""
			if index > 0 {
				token = fmt.Sprintf("page-%d", index)
			}
			next := ""
			if end < len(page.Resources) {
				next = fmt.Sprintf("page-%d", index+1)
			}
			pages = append(pages, testworld.ListPage{
				Scope:         page.Scope,
				AccountID:     page.AccountID,
				Region:        page.Region,
				TypeName:      page.TypeName,
				PageToken:     token,
				NextPageToken: next,
				Resources:     append([]testworld.Resource(nil), page.Resources[start:end]...),
			})
		}
	}
	world.ListResources = pages
}
