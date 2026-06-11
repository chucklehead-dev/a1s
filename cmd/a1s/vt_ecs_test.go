//go:build integration

package main

// Integration coverage for the ECS exec flow, mirroring the SSM session test
// in vt_ssm_test.go: a generated ECS-service world served by the in-process
// mock, the real tea.Program, 'x' → task resolve → confirm → the real
// ecs:ExecuteCommand against the mock (call shape asserted from the call log),
// and the tea.ExecProcess handoff exercised against a fake
// session-manager-plugin on PATH that records its argv and exits 0.
//
// Boundary: the mock does NOT model the session websocket protocol — the
// real plugin handoff (an actual interactive shell) is live-tier/manual
// coverage (docs/live-smoke-tests.md). This test proves the argv contract
// and the suspend/resume round-trip, not the session channel.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/testworld"
)

const (
	ecsTestCluster     = "test-cluster"
	ecsTestServiceName = "test-service"
	ecsTestTaskARN     = "arn:aws:ecs:us-east-1:123456789012:task/test-cluster/abc123def456"
	ecsTestContainer   = "app"
	// The identifier returned by CloudFormation for the service: a service ARN
	// with the cluster and service name embedded.
	ecsTestServiceARN = "arn:aws:ecs:us-east-1:123456789012:service/test-cluster/test-service"
)

// writeECSCorpus writes the AWS::ECS::Service schema into a temp corpus dir
// and returns the dir path. The schema pins the active type to ECS services
// so the 'x' hotkey is live.
func writeECSCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::ECS::Service",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/ServiceArn"},
		"properties": map[string]any{
			"ServiceArn":  map[string]any{"type": "string"},
			"ServiceName": map[string]any{"type": "string"},
			"ClusterArn":  map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AWS__ECS__Service_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestIntegration_ECSExecStartsAndHandsOffToPlugin drives the whole exec
// flow: 'x' opens the ECS exec modal (task resolution fires immediately against
// the mock), the single-task/single-container fast path skips the picker and
// goes directly to confirm, 'y' confirms, the real SDK client issues
// ExecuteCommand, and the ExecProcess handoff runs the fake plugin with the
// AWS-CLI-shaped argv (identical shape to the SSM session handoff).
func TestIntegration_ECSExecStartsAndHandsOffToPlugin(t *testing.T) {
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      41,
		Profile:   testworld.ProfileSwarm,
		Features:  &testworld.SwarmFeatures{}, // one region, one type, three rows
		CorpusDir: writeECSCorpus(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::ECS::Service" {
		t.Fatalf("active type = %s, want the ECS service corpus", world.Oracle.ActiveType)
	}
	region := world.Regions[0]

	// Override the oracle identifiers with a well-formed ECS service ARN so
	// ecsClusterAndServiceFromIdentifier can extract the cluster and service name.
	world.Oracle.Identifiers = []string{ecsTestServiceARN}
	world.Oracle.AllIdentifiers = []string{ecsTestServiceARN}

	// Add an ECS task fixture that belongs to this service.
	world.ECSTaskFixtures = append(world.ECSTaskFixtures, testworld.ECSTaskFixture{
		Region:               region,
		Cluster:              ecsTestCluster,
		ServiceName:          ecsTestServiceName,
		TaskARN:              ecsTestTaskARN,
		EnableExecuteCommand: true,
		Containers: []testworld.ECSContainerFixture{
			{Name: ecsTestContainer, Status: "RUNNING"},
		},
	})
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "ecs")

	argsPath := fakePlugin(t) // reused from vt_ssm_test.go
	h, callsPath := launchWorld(t, world)
	h.waitFor(ecsTestServiceARN)

	// tea.ExecProcess releases the terminal before running the plugin;
	// close the write end of the pipe so the input read loop can exit.
	_ = h.pw.Close()

	h.p.Send(tea.KeyPressMsg{Code: 'x', Text: "x"})
	// The modal opens in resolving phase and moves to confirm (single task,
	// single container: the fast path skips the picker).
	h.waitFor("ECS exec")
	h.waitFor("test-cluster")
	// Confirm.
	h.typeString("y")

	// ExecuteCommand hits the mock, the modal closes, the fake plugin runs and
	// exits 0, and the final status names the session.
	h.waitFor("ECS exec session ended:")

	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	var execTarget string
	execCalls := 0
	for _, call := range calls {
		if call.Service != "ecs" || call.Operation != "ExecuteCommand" {
			continue
		}
		execCalls++
		if !call.Matched {
			t.Errorf("ExecuteCommand call unmatched: %#v", call)
		}
		if call.Region != region {
			t.Errorf("ExecuteCommand signed for region %q, want %q", call.Region, region)
		}
		execTarget, _ = call.Request["task"].(string)
		if execTarget != ecsTestTaskARN {
			t.Errorf("ExecuteCommand task = %q, want %q", execTarget, ecsTestTaskARN)
		}
		if got, _ := call.Request["cluster"].(string); got != ecsTestCluster {
			t.Errorf("ExecuteCommand cluster = %q, want %q", got, ecsTestCluster)
		}
		if got, _ := call.Request["interactive"].(bool); !got {
			t.Errorf("ExecuteCommand interactive = %v, want true", got)
		}
	}
	if execCalls != 1 {
		t.Fatalf("observed %d ExecuteCommand calls, want 1", execCalls)
	}

	// The plugin received the AWS-CLI-shaped argv (identical to the SSM shape):
	// [session_json, region, "StartSession", profile, request_json, endpoint].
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
	// argv[4] is the request JSON with Target set to the task ARN.
	var request map[string]any
	if err := json.Unmarshal([]byte(args[4]), &request); err != nil {
		t.Fatalf("plugin argv[4] is not the request JSON: %v", err)
	}
	if got, _ := request["Target"].(string); got != ecsTestTaskARN {
		t.Errorf("plugin request Target = %q, want the task ARN %q", got, ecsTestTaskARN)
	}
	// argv[5] is the SSM endpoint (plugin speaks ssmmessages regardless of ECS/SSM).
	if endpoint := os.Getenv("AWS_ENDPOINT_URL"); args[5] != endpoint {
		t.Errorf("plugin argv[5] = %q, want the mock SSM endpoint %q", args[5], endpoint)
	}

	fm := h.finalModel()
	if fm.overlay != overlayNone {
		t.Errorf("final overlay = %v, want none after the handoff round-trip", fm.overlay)
	}
	// ecsTestTaskARN = ".../test-cluster/abc123def456" → last path component = "abc123def456".
	if !strings.Contains(fm.status, "ECS exec session ended: abc123def456") {
		t.Errorf("final status = %q, want the ended notice with the task short ID", fm.status)
	}
}
