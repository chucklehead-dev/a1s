// mine-swarm runs the swarm-testing trigger/suppressor analysis (Groce et
// al., ISSTA 2012) over a run-sdk-mock-profiles.sh output root: for every
// world feature and action group, compare its presence rate in FAILING runs
// against PASSING runs. Features over-represented in failures are likely
// triggers; under-represented ones are likely suppressors — together they
// sketch a minimal reproduction before anyone reads a trace.
//
// Inputs per run (only swarm-profile rows of summary.tsv are mined):
//   - summary.tsv row: PASS|FAIL <profile> <seed> <duration> <output_path>
//   - <output_path>/run-identity.json: {profile, seed, actionSeed, noResize}
//   - <output_path>/scenario/scenario.json: swarmFeatures (the world vector)
//
// The action vector is re-derived from actionSeed via the bit-exact PRNG
// port (testworld.RollActionVector) — runs need no extra artifacts.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

type runIdentity struct {
	Profile    string `json:"profile"`
	Seed       int64  `json:"seed"`
	ActionSeed int64  `json:"actionSeed"`
	NoResize   bool   `json:"noResize"`
}

type featureStat struct {
	Feature     string  `json:"feature"`
	FailPresent int     `json:"failPresent"`
	FailTotal   int     `json:"failTotal"`
	PassPresent int     `json:"passPresent"`
	PassTotal   int     `json:"passTotal"`
	Delta       float64 `json:"delta"`
}

func main() {
	var runsRoot, jsonPath string
	flag.StringVar(&runsRoot, "runs", "", "run-sdk-mock-profiles.sh output root (contains summary.tsv)")
	flag.StringVar(&jsonPath, "json", "", "optional path for the full JSON report")
	flag.Parse()
	if runsRoot == "" {
		fmt.Fprintln(os.Stderr, "usage: mine-swarm --runs <output-root> [--json report.json]")
		os.Exit(2)
	}
	stats, failures, passes, err := mine(runsRoot)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	printReport(os.Stdout, stats, failures, passes)
	if jsonPath != "" {
		data, _ := json.MarshalIndent(map[string]any{
			"failures": failures,
			"passes":   passes,
			"features": stats,
		}, "", "  ")
		if err := os.WriteFile(jsonPath, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if failures == 0 {
		fmt.Println("\nno failing swarm runs — nothing to attribute (collect more seeds)")
	}
}

func mine(runsRoot string) ([]featureStat, int, int, error) {
	rows, err := readSummary(filepath.Join(runsRoot, "summary.tsv"))
	if err != nil {
		return nil, 0, 0, err
	}
	failPresent := map[string]int{}
	passPresent := map[string]int{}
	names := map[string]bool{}
	failures, passes := 0, 0
	for _, row := range rows {
		features, err := runFeatures(row.outputPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "skipping %s: %v\n", row.outputPath, err)
			continue
		}
		if row.failed {
			failures++
		} else {
			passes++
		}
		for name, present := range features {
			names[name] = true
			if present {
				if row.failed {
					failPresent[name]++
				} else {
					passPresent[name]++
				}
			}
		}
	}
	stats := make([]featureStat, 0, len(names))
	for name := range names {
		s := featureStat{
			Feature:     name,
			FailPresent: failPresent[name],
			FailTotal:   failures,
			PassPresent: passPresent[name],
			PassTotal:   passes,
		}
		s.Delta = rate(s.FailPresent, s.FailTotal) - rate(s.PassPresent, s.PassTotal)
		stats = append(stats, s)
	}
	sort.Slice(stats, func(i, j int) bool {
		if d := math.Abs(stats[i].Delta) - math.Abs(stats[j].Delta); d != 0 {
			return d > 0
		}
		return stats[i].Feature < stats[j].Feature
	})
	return stats, failures, passes, nil
}

type summaryRow struct {
	failed     bool
	outputPath string
}

// readSummary keeps only swarm-profile rows: curated profiles have no
// feature vectors to attribute.
func readSummary(path string) ([]summaryRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []summaryRow
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) < 5 || fields[0] == "status" {
			continue
		}
		if fields[1] != testworld.ProfileSwarm {
			continue
		}
		rows = append(rows, summaryRow{failed: fields[0] == "FAIL", outputPath: fields[4]})
	}
	return rows, scanner.Err()
}

// runFeatures flattens one run's identity into named booleans: the world's
// swarmFeatures plus the re-derived action groups.
func runFeatures(outputPath string) (map[string]bool, error) {
	var identity runIdentity
	if err := readJSON(filepath.Join(outputPath, "run-identity.json"), &identity); err != nil {
		return nil, err
	}
	var world testworld.World
	if err := readJSON(filepath.Join(outputPath, "scenario", "scenario.json"), &world); err != nil {
		return nil, err
	}
	if world.Features == nil {
		return nil, fmt.Errorf("scenario has no swarmFeatures")
	}
	w := world.Features
	v := testworld.RollActionVector(uint32(identity.ActionSeed), identity.NoResize)
	return map[string]bool{
		"world.paginate":                 w.Paginate,
		"world.emptyFinalPage":           w.EmptyFinalPage,
		"world.transientErrors":          w.TransientErrors,
		"world.permanentError":           w.PermanentError,
		"world.multiRegion":              w.MultiRegion,
		"world.manyTypes":                w.ManyTypes,
		"world.manyRows":                 w.ManyRows,
		"actions.resizeTerminal":         v.ResizeTerminal,
		"actions.genericNavigation":      v.GenericNavigation,
		"actions.browserReadOnlyActions": v.BrowserReadOnlyActions,
		"actions.overlayActions":         v.OverlayActions,
		"actions.pickerInput":            v.PickerInput,
		"actions.writeCancelEntrypoints": v.WriteCancelEntrypoints,
	}, nil
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

func rate(present, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(present) / float64(total)
}

func printReport(out *os.File, stats []featureStat, failures, passes int) {
	fmt.Fprintf(out, "swarm runs: %d failing, %d passing\n\n", failures, passes)
	fmt.Fprintf(out, "%-34s %12s %12s %8s\n", "feature", "fail-rate", "pass-rate", "delta")
	for _, s := range stats {
		label := ""
		switch {
		case failures == 0 || passes == 0:
			// One-sided data: rates are still informative, deltas are not.
		case s.Delta >= 0.25:
			label = "  <- likely trigger"
		case s.Delta <= -0.25:
			label = "  <- likely suppressor"
		}
		fmt.Fprintf(out, "%-34s %5d/%-6d %5d/%-6d %+7.2f%s\n",
			s.Feature, s.FailPresent, s.FailTotal, s.PassPresent, s.PassTotal, s.Delta, label)
	}
	fmt.Fprintf(out, "\n%s\n", strconv.Quote("trigger: present when runs fail; suppressor: present when runs pass"))
}
