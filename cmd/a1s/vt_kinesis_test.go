//go:build integration

package main

// Integration-tier Kinesis shard tailer coverage: a real tea.Program resumes
// into a demo world that carries two Kinesis streams and seeded records.
// The test:
//
//  1. Switches to the AWS::Kinesis::Stream type via the command palette alias.
//  2. Presses enter on the first stream row to open the shard table overlay.
//  3. Presses enter (no marks → cursor shard) to start a TRIM_HORIZON tail.
//  4. Verifies the event-stream pane opens as KindKinesis with seeded records.
//
// The shard table opening (overlay flip), shard listing (ListShards round-trip
// through the mock), and record delivery (GetShardIterator + GetRecords through
// the mock, real SDK client, real KinesisAdapter) are all exercised end-to-end.

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

func TestIntegration_KinesisShardTailerReceivesSeededRecords(t *testing.T) {
	dir := t.TempDir()
	world, err := testworld.Generate(testworld.GenerateOptions{Seed: 1, Profile: testworld.ProfileDemo})
	if err != nil {
		t.Fatal(err)
	}
	// Demo world must have the Kinesis type.
	kinesisFound := false
	for _, rt := range world.ResourceTypes {
		if rt.TypeName == "AWS::Kinesis::Stream" {
			kinesisFound = true
			break
		}
	}
	if !kinesisFound {
		t.Fatal("demo world does not carry AWS::Kinesis::Stream; generator fixture missing")
	}
	if len(world.KinesisShards) == 0 {
		t.Fatal("demo world has no KinesisShards fixtures")
	}
	if len(world.KinesisRecords) == 0 {
		t.Fatal("demo world has no KinesisRecords fixtures")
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
		"AWS_ENDPOINT_URL_KINESIS":            srv.URL,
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

	h := startVT(t, newModel(st, cfg, creds))

	// The demo world resumes on the resource-list screen. Wait for the active
	// type's first row to be rendered so the list has settled.
	firstRow := firstActiveTypeRow(world)
	if firstRow == "" {
		t.Fatal("oracle has no rows for active type")
	}
	h.waitFor(firstRow)

	// Switch to AWS::Kinesis::Stream via the command palette (`:` + alias + enter).
	h.p.Send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeString("kinesis-stream")
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	// Wait for the Kinesis stream rows (added by addDemoKinesisType).
	h.waitFor("demo-events")

	// Press enter on the first stream row (demo-events) to open the shard table.
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	// The shard table overlay lists shards; wait for the first shard to appear.
	h.waitFor("shardId-000000000000")

	// Switch to TRIM_HORIZON so seeded records are returned immediately
	// (default is LATEST, which would return 0 records from the mock).
	h.p.Send(tea.KeyPressMsg{Code: 't', Text: "t"})
	// Press enter (no marks → cursor shard = shardId-000000000000, TRIM_HORIZON).
	h.p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// The event-stream pane should open; the header renders "kinesis(demo-events)".
	h.waitFor("kinesis(demo-events)")

	fm := h.finalModel()
	if fm.overlay != overlayEventStream {
		t.Fatalf("final overlay = %v, want overlayEventStream", fm.overlay)
	}
	pane := fm.streams.Pane
	if pane.Kind != streams.KindKinesis {
		t.Fatalf("pane.Kind = %v, want KindKinesis", pane.Kind)
	}
	if pane.Target != "demo-events" {
		t.Fatalf("pane.Target = %q, want demo-events", pane.Target)
	}

	// After TRIM_HORIZON, at least one shard's seeded records (5 per shard)
	// must be visible in the pane. The first Fetch covers shardId-000000000000.
	if len(pane.Events) == 0 {
		t.Fatal("pane holds 0 events after TRIM_HORIZON tail; expected seeded records")
	}
	for _, e := range pane.Events {
		if e.Kind != streams.KindKinesis {
			t.Errorf("event.Kind = %v, want KindKinesis", e.Kind)
		}
		if e.Actor == "" {
			t.Error("event.Actor (PartitionKey) is empty")
		}
	}

	// Verify that ListShards and GetRecords were called.
	calls, err := testworld.LoadCalls(filepath.Join(dir, "calls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	report := testworld.CheckCalls(world, calls)
	if report.Observed["kinesis.ListShards"] == 0 {
		t.Error("no kinesis.ListShards call reached the mock")
	}
	if report.Observed["kinesis.GetRecords"] == 0 {
		t.Error("no kinesis.GetRecords call reached the mock")
	}
}
