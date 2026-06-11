//go:build integration

package main

// Integration test for the Lambda invoke flow: editor → confirm → invoke →
// result view, end-to-end against the testworld mock.
//
// The test uses the documented headless ExecProcess lesson from
// vt_mock_surfaces_test.go: pw.Close() before sending the `i` key so the
// editor ExecProcess can proceed (the harness's idle io.Pipe only reaches EOF
// after the write end is closed).

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/config"
	"github.com/chucklehead-dev/a1s/internal/testworld"
)

// writeLambdaCorpus writes a minimal AWS::Lambda::Function schema so the
// generator will pick it as the active type. The identifier is FunctionName
// (the primary identifier in the real schema); runtime, handler, and role are
// added to give the detail view something to show.
func writeLambdaCorpus(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	schema := map[string]any{
		"typeName":          "AWS::Lambda::Function",
		"provisioningType":  "FULLY_MUTABLE",
		"primaryIdentifier": []string{"/properties/FunctionName"},
		"properties": map[string]any{
			"FunctionName": map[string]any{"type": "string"},
			"Runtime":      map[string]any{"type": "string"},
			"Handler":      map[string]any{"type": "string"},
			"Role":         map[string]any{"type": "string"},
		},
		"handlers": map[string]any{"read": map[string]any{}, "list": map[string]any{}},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	// Generator picks the schema file by typeName; the file name follows the
	// double-underscore convention used by the real corpus.
	if err := os.WriteFile(filepath.Join(dir, "AWS__Lambda__Function_schema.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// launchLambdaWorld builds a Lambda world, adds a Lambda function fixture,
// and materializes it for integration testing. Returns the harness, calls path,
// and the first oracle function name.
func launchLambdaWorld(t *testing.T, readOnly bool) (*vtHarness, string, string) {
	t.Helper()
	world, err := testworld.Generate(testworld.GenerateOptions{
		Seed:      41,
		Profile:   testworld.ProfileSwarm,
		Features:  &testworld.SwarmFeatures{},
		CorpusDir: writeLambdaCorpus(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if world.Oracle.ActiveType != "AWS::Lambda::Function" {
		t.Fatalf("active type = %s, want AWS::Lambda::Function", world.Oracle.ActiveType)
	}
	functionName := world.Oracle.Identifiers[0]
	region := world.Regions[0]
	world.LambdaFunctions = []testworld.LambdaFunctionFixture{
		{Region: region, FunctionName: functionName, ExecutedVersion: "$LATEST"},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "lambda")

	dir := t.TempDir()
	if err := testworld.Materialize(dir, world); err != nil {
		t.Fatal(err)
	}
	callsPath := filepath.Join(dir, "calls.jsonl")
	srv := httptest.NewServer(testworld.NewMockHandler(world, callsPath))
	t.Cleanup(srv.Close)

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
	m := newModel(st, cfg, creds)
	if readOnly {
		m.readOnly = true
	}
	return startVT(t, m), callsPath, functionName
}

// TestIntegration_LambdaInvokeFlowEchoesPayload drives the full Lambda invoke
// flow: `i` opens the scripted $EDITOR (writes `{"ping":"pong"}`), the modal
// advances to confirm, `y` invokes the function, and the result view contains
// the echo payload and the mock's log tail.
func TestIntegration_LambdaInvokeFlowEchoesPayload(t *testing.T) {
	// The scripted editor writes a valid JSON payload that the mock will echo.
	const payload = `{"ping":"pong"}`
	t.Setenv("EDITOR", scriptedEditor(t, payload))

	h, callsPath, functionName := launchLambdaWorld(t, false)
	// Wait for the first function to appear in the list.
	h.waitFor(functionName)

	// Navigate to the top of the list.
	for i := 0; i < 8; i++ {
		h.p.Send(tea.KeyPressMsg{Code: 'k', Text: "k"})
		time.Sleep(10 * time.Millisecond)
	}

	// Close the harness pipe before pressing `i`: tea.ExecProcess blocks until
	// the TUI's input read-loop exits (harness EOF). Matches the pattern in
	// TestIntegration_CreateFlowPollsAndRefreshes.
	_ = h.pw.Close()

	h.p.Send(tea.KeyPressMsg{Code: 'i', Text: "i"})

	// Wait for the confirm phase: function name and danger language.
	h.waitFor(functionName)
	h.waitFor("side effects run")

	// Confirm the invocation.
	h.typeString("y")

	// The result view: mock echoes the payload synchronously.
	h.waitFor("200")
	h.waitFor("ping")
	h.waitFor("REPORT")

	// Confirm the mock observed exactly one lambda:Invoke call.
	waitForCalls(t, callsPath, "lambda:Invoke", func(calls []testworld.CallRecord) bool {
		return countCalls(calls, "lambda", "Invoke") >= 1
	})
	calls, err := testworld.LoadCalls(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	invokes := countCalls(calls, "lambda", "Invoke")
	if invokes != 1 {
		t.Errorf("observed %d lambda:Invoke calls, want 1", invokes)
	}
	for _, call := range calls {
		if call.Service != "lambda" || call.Operation != "Invoke" {
			continue
		}
		if !call.AuthorizationPresent {
			t.Error("lambda:Invoke missing Authorization header")
		}
		if !call.Matched {
			t.Errorf("lambda:Invoke unmatched: %s", call.Error)
		}
		if !strings.HasSuffix(call.Path, "/invocations") {
			t.Errorf("lambda:Invoke path = %q, want …/invocations", call.Path)
		}
	}
}

// TestIntegration_LambdaInvokeReadOnlyIsBlocked verifies that the read-only
// gate blocks `i` before the invoke modal opens.
func TestIntegration_LambdaInvokeReadOnlyIsBlocked(t *testing.T) {
	h, callsPath, functionName := launchLambdaWorld(t, true /* readOnly */)
	h.waitFor(functionName)

	// In read-only mode, `i` must show the status notice and NOT open the overlay.
	h.p.Send(tea.KeyPressMsg{Code: 'i', Text: "i"})
	h.waitFor("read-only")

	fm := h.finalModel()
	if fm.overlay == overlayInvoke {
		t.Error("read-only mode allowed the invoke overlay to open")
	}
	calls, _ := testworld.LoadCalls(callsPath)
	if n := countCalls(calls, "lambda", "Invoke"); n != 0 {
		t.Errorf("read-only mode sent %d lambda:Invoke calls", n)
	}
}
