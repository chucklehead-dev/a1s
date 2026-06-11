//go:build integration

package main

// Integration coverage for the SSM session flow, in the oracle/mock shape of
// vt_mock_surfaces_test.go: a generated EC2-instance world served by the
// in-process mock, the real tea.Program, '!' → picker → confirm → the real
// ssm:StartSession against the mock (call shape asserted from the call log),
// and the tea.ExecProcess handoff exercised against a fake
// session-manager-plugin on PATH that records its argv and exits 0.
//
// Boundary: the mock does NOT model the session websocket protocol — the
// real plugin handoff (an actual shell / forwarded port) is live-tier/manual
// coverage (docs/live-smoke-tests.md). This test proves the argv contract
// and the suspend/resume round-trip, not the session channel.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// writeSSMCorpus pins the world's single type to AWS::EC2::Instance so the
// '!' hotkey is live.
func writeSSMCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::EC2::Instance",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/InstanceId"},
		"properties": map[string]any{
			"InstanceId":   map[string]any{"type": "string"},
			"InstanceType": map[string]any{"type": "string"},
			"Arn":          map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__EC2__Instance_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakePlugin puts an executable session-manager-plugin on PATH that records
// its argv (one arg per line) and exits 0, returning the record path.
func fakePlugin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args.txt")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argsPath + "\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "session-manager-plugin"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsPath
}

// TestIntegration_SSMSessionStartsAndHandsOffToPlugin drives the whole shell
// flow: '!' opens the picker (verification fires immediately against the
// mock), 's' + 'y' confirm, the real SDK client issues StartSession, and the
// ExecProcess handoff runs the fake plugin with the AWS-CLI-shaped argv.
func TestIntegration_SSMSessionStartsAndHandsOffToPlugin(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      31,
		Profile:   testworld.ProfileSwarm,
		Features:  &testworld.SwarmFeatures{}, // all off: one region, one type, three rows
		CorpusDir: writeSSMCorpus(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::EC2::Instance" {
		t.Fatalf("active type = %s, want the EC2 instance corpus", world.Oracle.ActiveType)
	}
	region := world.Regions[0]
	for _, id := range world.Oracle.Identifiers {
		world.SSMInstances = append(world.SSMInstances, testworld.SSMInstanceFixture{
			Region:       region,
			InstanceID:   id,
			PingStatus:   "Online",
			PlatformName: "Amazon Linux",
			AgentVersion: "3.3.0.0",
		})
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "ssm")

	argsPath := fakePlugin(t)
	h, callsPath := launchWorld(t, world)
	for _, id := range world.Oracle.Identifiers {
		h.waitFor(id)
	}

	// tea.ExecProcess releases the terminal before running the plugin, and
	// that release BLOCKS until the input read loop exits — which, for the
	// harness's idle io.Pipe input, only happens at EOF (see the create flow
	// test). Close the write end now; keys keep flowing via p.Send.
	_ = h.pw.Close()

	h.p.Send(tea.KeyPressMsg{Code: '!', Text: "!"})
	h.waitFor("SSM session")
	// The open-time verification answered through the mock.
	h.waitFor("Online (Amazon Linux)")
	waitForCalls(t, callsPath, "DescribeInstanceInformation", func(calls []testworld.CallRecord) bool {
		return countCalls(calls, "ssm", "DescribeInstanceInformation") > 0
	})

	h.typeString("s")
	h.waitFor("Hand the terminal to session-manager-plugin?")
	h.typeString("y")

	// StartSession hits the mock, the modal closes, the fake plugin runs and
	// exits 0, and the final status names the kind and instance.
	h.waitFor("shell session ended:")

	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	oracle := map[string]bool{}
	for _, id := range world.Oracle.Identifiers {
		oracle[id] = true
	}
	var target string
	starts := 0
	for _, call := range calls {
		if call.Service != "ssm" || call.Operation != "StartSession" {
			continue
		}
		starts++
		if !call.Matched {
			t.Errorf("StartSession call unmatched: %#v", call)
		}
		if call.Region != region {
			t.Errorf("StartSession signed for region %q, want the origin scope's %q", call.Region, region)
		}
		target, _ = call.Request["Target"].(string)
		if !oracle[target] {
			t.Errorf("StartSession target %q is not an oracle identifier", target)
		}
		if doc, ok := call.Request["DocumentName"]; ok {
			t.Errorf("shell StartSession carried DocumentName %v, want the service default", doc)
		}
	}
	if starts != 1 {
		t.Fatalf("observed %d StartSession calls, want 1", starts)
	}

	// The plugin received the AWS-CLI-shaped argv.
	deadline := time.Now().Add(3 * time.Second)
	var raw []byte
	for time.Now().Before(deadline) {
		if raw, err = os.ReadFile(argsPath); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("the fake plugin never recorded argv: %v", err)
	}
	args := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(args) != 6 {
		t.Fatalf("plugin argv length = %d, want 6: %q", len(args), args)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(args[0]), &payload); err != nil {
		t.Fatalf("plugin argv[0] is not the session JSON: %v", err)
	}
	for _, key := range []string{"SessionId", "TokenValue", "StreamUrl"} {
		if payload[key] == "" {
			t.Errorf("plugin session payload missing %s: %#v", key, payload)
		}
	}
	if args[1] != region || args[2] != "StartSession" {
		t.Errorf("plugin argv[1:3] = %v, want [%s StartSession]", args[1:3], region)
	}
	var request map[string]any
	if err := json.Unmarshal([]byte(args[4]), &request); err != nil {
		t.Fatalf("plugin argv[4] is not the request JSON: %v", err)
	}
	if got, _ := request["Target"].(string); got != target {
		t.Errorf("plugin request target = %q, want the StartSession target %q", got, target)
	}
	if endpoint := os.Getenv("AWS_ENDPOINT_URL"); args[5] != endpoint {
		t.Errorf("plugin argv[5] = %q, want the mock endpoint %q", args[5], endpoint)
	}

	fm := h.finalModel()
	if fm.overlay != overlayNone {
		t.Errorf("final overlay = %v, want none after the handoff round-trip", fm.overlay)
	}
	if !strings.Contains(fm.status, fmt.Sprintf("shell session ended: %s", target)) {
		t.Errorf("final status = %q, want the ended notice for %s", fm.status, target)
	}
}
