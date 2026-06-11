//go:build integration

package main

// Integration-tier metrics-pane coverage (the oracle pattern): a real
// tea.Program resumes into a demo world — whose active type is
// AWS::Logs::LogGroup, a metrics-catalogued type — over the in-process
// testworld mock, opens the metrics pane with 'M' through the REAL cloudwatch
// SDK client, and validates the final pane state against the generator's
// oracle (the catalogued chart labels) and the mock's served series.

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestIntegration_MetricsPaneMatchesOracle(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{Seed: 1, Profile: testworld.ProfileDemo})
	if err != nil {
		t.Fatal(err)
	}
	if len(world.Oracle.MetricChartLabels) == 0 {
		t.Fatalf("demo world active type %s carries no metric chart labels; the metrics pane needs a catalogued type", world.Oracle.ActiveType)
	}
	if err := testworld.Materialize(dir, world); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(testworld.NewMockHandler(world, filepath.Join(dir, "calls.jsonl")))
	defer srv.Close()

	for key, value := range map[string]string{
		"AWS_CONFIG_FILE":                     filepath.Join(dir, "aws", "config"),
		"AWS_SHARED_CREDENTIALS_FILE":         filepath.Join(dir, "aws", "credentials"),
		"AWS_PROFILE":                         "a1s-mock",
		"AWS_SDK_LOAD_CONFIG":                 "1",
		"AWS_EC2_METADATA_DISABLED":           "true",
		"AWS_REGION":                          "us-east-1",
		"AWS_DEFAULT_REGION":                  "us-east-1",
		"AWS_ENDPOINT_URL":                    srv.URL,
		"AWS_ENDPOINT_URL_STS":                srv.URL,
		"AWS_ENDPOINT_URL_CLOUDCONTROL":       srv.URL,
		"AWS_ENDPOINT_URL_CLOUDFORMATION":     srv.URL,
		"AWS_ENDPOINT_URL_CLOUDWATCH":         srv.URL,
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS": "false",
	} {
		t.Setenv(key, value)
	}

	st, err := config.NewStore(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := st.Creds.Load()
	if err != nil {
		t.Fatal(err)
	}

	firstRow := firstActiveTypeRow(world)
	if firstRow == "" {
		t.Fatal("no first row for the active type")
	}
	wantLabels := world.Oracle.MetricChartLabels

	h := startVT(t, newModel(st, cfg, creds))
	h.waitFor(firstRow)

	h.p.Send(tea.KeyPressMsg{Code: 'M', Text: "M"})
	// The pane header renders once the overlay opens; the last chart label
	// rendering proves the catalogued charts resolved and the batch returned.
	h.waitFor("metrics(" + firstRow + ")")
	h.waitFor(wantLabels[len(wantLabels)-1])

	fm := h.finalModel()
	if fm.overlay != overlayMetrics {
		t.Fatalf("final overlay = %v, want overlayMetrics", fm.overlay)
	}
	pane := fm.metrics.Pane
	if pane.Target != firstRow {
		t.Fatalf("pane target = %q, want %q", pane.Target, firstRow)
	}
	if pane.Loading {
		t.Fatal("pane still loading after the batch rendered")
	}
	if len(pane.Charts) != len(wantLabels) {
		t.Fatalf("pane holds %d charts, oracle has %d labels", len(pane.Charts), len(wantLabels))
	}
	for i, want := range wantLabels {
		if pane.Charts[i].Label != want {
			t.Errorf("chart[%d] label = %q, want %q (catalog order)", i, pane.Charts[i].Label, want)
		}
		if !pane.Charts[i].Loaded {
			t.Errorf("chart[%d] (%q) not loaded; the served series must reach the pane", i, want)
		}
		if len(pane.Charts[i].Values) == 0 {
			t.Errorf("chart[%d] (%q) has no points; the mock served a non-empty series", i, want)
		}
	}

	// The mock's call log must show the metrics read went through the modeled
	// operation, exactly once (one batched call), and nothing unmatched.
	calls, err := testworld.LoadCalls(filepath.Join(dir, "calls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	report := testworld.CheckCalls(world, calls)
	if report.Observed["cloudwatch.GetMetricData"] == 0 {
		t.Fatal("no GetMetricData call reached the mock")
	}
	if len(report.Unmatched) != 0 {
		t.Fatalf("unmatched mock calls: %#v", report.Unmatched)
	}
}
