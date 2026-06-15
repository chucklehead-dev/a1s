package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func main() {
	var opts testworld.GenerateOptions
	var out string
	flag.Int64Var(&opts.Seed, "seed", 1, "deterministic scenario seed")
	flag.StringVar(&opts.Profile, "profile", testworld.ProfileListBasic, "swarm profile")
	flag.StringVar(&opts.CorpusDir, "corpus-dir", "", "CloudFormation schema corpus directory")
	flag.IntVar(&opts.TypeCount, "type-count", 0, "number of resource types to include")
	flag.IntVar(&opts.RowsPerType, "rows", 0, "rows per type and region")
	flag.StringVar(&opts.DemoStory, "demo-story", "", "opt-in demo story to layer onto the world")
	flag.StringVar(&out, "out", "", "directory to materialize scenario files into")
	flag.Parse()

	if out == "" {
		fmt.Fprintln(os.Stderr, "--out is required")
		os.Exit(2)
	}
	world, err := testworld.Generate(opts)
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
	}
	_ = json.NewEncoder(os.Stdout).Encode(summary)
}
