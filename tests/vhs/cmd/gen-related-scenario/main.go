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

	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:         seed,
		RelationPair: true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate scenario: %v\n", err)
		os.Exit(1)
	}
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
