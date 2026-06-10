package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func main() {
	var scenarioPath, callsPath, reportPath string
	flag.StringVar(&scenarioPath, "scenario", "", "scenario.json path")
	flag.StringVar(&callsPath, "calls", "", "JSONL call log path")
	flag.StringVar(&reportPath, "report", "", "optional report output path")
	flag.Parse()

	if scenarioPath == "" || callsPath == "" {
		fmt.Fprintln(os.Stderr, "--scenario and --calls are required")
		os.Exit(2)
	}
	world, err := testworld.LoadWorld(scenarioPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load scenario: %v\n", err)
		os.Exit(1)
	}
	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load calls: %v\n", err)
		os.Exit(1)
	}
	report := testworld.CheckCalls(world, calls)
	data, _ := json.MarshalIndent(report, "", "  ")
	data = append(data, '\n')
	if reportPath != "" {
		if err := os.WriteFile(reportPath, data, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "write report: %v\n", err)
			os.Exit(1)
		}
	} else {
		_, _ = os.Stdout.Write(data)
	}
	if !report.Passed() {
		os.Exit(1)
	}
}
