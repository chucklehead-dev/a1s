//go:build integration

package main

// Integration-tier event-stream coverage (the oracle pattern): a real
// tea.Program resumes into a demo world — whose active type is
// AWS::Logs::LogGroup — over the in-process testworld mock, opens the logs
// pane with 'l' through the REAL SDK clients, and validates the final pane
// state against the generator's oracle. Live tail is NOT exercised here:
// the mock deliberately does not model the streaming protocol, so the dial
// fails over to the documented poll path; live tail is live-tier/manual
// coverage.

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestIntegration_LogStreamPaneMatchesOracle(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{Seed: 1, Profile: testworld.ProfileDemo})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::Logs::LogGroup" {
		t.Fatalf("demo world active type = %s; the logs pane needs AWS::Logs::LogGroup", world.Oracle.ActiveType)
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
		"AWS_ENDPOINT_URL_CLOUDWATCH_LOGS":    srv.URL,
		"AWS_ENDPOINT_URL_CLOUDTRAIL":         srv.URL,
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

	// The demo world's first list page leads with this row; the cursor rests
	// on it after resume, so 'l' opens ITS log group (group == identifier
	// for AWS::Logs::LogGroup).
	firstRow := firstActiveTypeRow(world)
	wantMessages := world.Oracle.LogMessagesByGroup[firstRow]
	if len(wantMessages) == 0 {
		t.Fatalf("oracle has no log messages for %q", firstRow)
	}

	h := startVT(t, newModel(st, cfg, creds))
	h.waitFor(firstRow)

	h.p.Send(tea.KeyPressMsg{Code: 'l', Text: "l"})
	// The pane header renders once the overlay opens; the last fixture
	// message landing proves the whole window paged through the real client.
	h.waitFor("logs(" + firstRow + ")")
	h.waitFor(wantMessages[len(wantMessages)-1])

	fm := h.finalModel()
	if fm.overlay != overlayEventStream {
		t.Fatalf("final overlay = %v, want overlayEventStream", fm.overlay)
	}
	pane := fm.streams.Pane
	if pane.Kind != streams.KindLogs || pane.Target != firstRow {
		t.Fatalf("pane = %v(%q), want logs(%q)", pane.Kind, pane.Target, firstRow)
	}
	if pane.Loading {
		t.Fatal("pane still loading after every fixture message rendered")
	}
	if len(pane.Events) != len(wantMessages) {
		t.Fatalf("pane holds %d events, oracle has %d — the window read must neither drop nor invent events",
			len(pane.Events), len(wantMessages))
	}
	for i, want := range wantMessages {
		if pane.Events[i].Summary != want {
			t.Errorf("event[%d] = %q, want %q (chronological oracle order)", i, pane.Events[i].Summary, want)
		}
		if pane.Events[i].Kind != streams.KindLogs {
			t.Errorf("event[%d] kind = %v, want logs", i, pane.Events[i].Kind)
		}
	}

	// The mock's call log must show the logs read went through the modeled
	// operation (and nothing unmatched).
	calls, err := testworld.LoadCalls(filepath.Join(dir, "calls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	report := testworld.CheckCalls(world, calls)
	if report.Observed["logs.FilterLogEvents"] == 0 {
		t.Fatal("no FilterLogEvents call reached the mock")
	}
	if len(report.Unmatched) != 0 {
		t.Fatalf("unmatched mock calls: %#v", report.Unmatched)
	}
}

// firstActiveTypeRow is the identifier the list cursor rests on after
// resume: the first row of the active type's first page.
func firstActiveTypeRow(world testworld.World) string {
	for _, page := range world.ListResources {
		if page.TypeName == world.Oracle.ActiveType && page.PageToken == "" && len(page.Resources) > 0 {
			return page.Resources[0].Identifier
		}
	}
	return ""
}
