package invoke

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// fakeHost records app effects; the package tests assert on them plus modal
// state, never on a real model.
type fakeHost struct {
	status string
	busy   bool
	closed int
}

func (h *fakeHost) SetStatus(status string) { h.status = status }
func (h *fakeHost) SetBusy(busy bool) tea.Cmd {
	h.busy = busy
	return nil
}
func (h *fakeHost) CloseInvokeOverlay() { h.closed++ }

// fakeInvoker records lambda:Invoke calls.
type fakeInvoker struct {
	result awsclient.InvokeResult
	err    error
	calls  []awsclient.InvokeRequest
}

func (f *fakeInvoker) InvokeFunction(_ context.Context, req awsclient.InvokeRequest) (awsclient.InvokeResult, error) {
	f.calls = append(f.calls, req)
	return f.result, f.err
}

func testComponent() *Component {
	c := New(Options{Keys: appkeys.Default(), Styles: theme.FromPalette(theme.Default)})
	return &c
}

func keyPress(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	default:
		r := []rune(s)[0]
		return tea.KeyPressMsg{Code: r, Text: s}
	}
}

// writeTempPayload writes content to a temp file matching the invoke naming
// convention and returns the path.
// armEditor arms the modal's shared editor round-trip with content
// (editbuf.Flow writes it to a real temp file) and returns the live path —
// as if OpenModal had opened $EDITOR and the operator saved that buffer.
func armEditor(t *testing.T, c *Component, content string) string {
	t.Helper()
	if _, err := c.Modal.editor.Open("invoke", content, editorClosedMsg); err != nil {
		t.Fatalf("arm editor: %v", err)
	}
	path := c.Modal.editor.Path()
	t.Cleanup(func() { os.Remove(path) })
	return path
}

func successInvoker(payload []byte, logTail string) *fakeInvoker {
	return &fakeInvoker{result: awsclient.InvokeResult{
		StatusCode:      200,
		ExecutedVersion: "$LATEST",
		Payload:         payload,
		LogTail:         logTail,
	}}
}

// TestConfirmFlowInvokesAndShowsResult exercises the editor-close → confirm → invoke → result path.
func TestConfirmFlowInvokesAndShowsResult(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	inv := successInvoker([]byte(`{"ok":true}`), "REPORT Duration: 5ms")

	// Fake an OpenModal by setting up the state a real open would produce.
	c.Modal.Gen = 1
	c.Modal.Phase = PhaseEditor
	c.Modal.FunctionName = "my-function"
	c.Modal.ScopeLabel = "dev us-east-1"
	c.Modal.invoker = inv
	path := armEditor(t, c, `{"key":"value"}`)

	// Simulate editor close with valid JSON.
	cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Fatalf("valid editor close returned a command, want nil (advance to confirm): %v", cmd)
	}
	if c.Modal.Phase != PhaseConfirm {
		t.Fatalf("phase = %v, want confirm", c.Modal.Phase)
	}

	// Confirm: fires the invoke command.
	cmd = c.UpdateModal(h, keyPress("y"))
	if cmd == nil {
		t.Fatal("confirm must return the invoke command")
	}
	if c.Modal.Phase != PhaseInvoking {
		t.Fatalf("phase = %v, want invoking", c.Modal.Phase)
	}
	if !h.busy {
		t.Error("spinner must be armed during invoke")
	}
	// Run the command synchronously.
	msg := cmd()
	result, ok := msg.(InvokeResultMsg)
	if !ok {
		t.Fatalf("cmd returned %T, want InvokeResultMsg", msg)
	}
	if result.Gen != c.Modal.Gen {
		t.Errorf("result gen = %d, want %d", result.Gen, c.Modal.Gen)
	}

	// Deliver the result.
	c.HandleInvokeResult(h, result)
	if c.Modal.Phase != PhaseResult {
		t.Fatalf("phase = %v, want result", c.Modal.Phase)
	}
	if h.busy {
		t.Error("spinner must be cleared after invoke")
	}

	// Verify view renders key fields.
	view := c.ModalView()
	for _, want := range []string{"my-function", "200", "true", "Duration: 5ms"} {
		if !strings.Contains(view, want) {
			t.Errorf("result view missing %q:\n%s", want, view)
		}
	}

	// len should reflect the payload we sent.
	if len(inv.calls) != 1 {
		t.Fatalf("invoke called %d times, want 1", len(inv.calls))
	}
	if string(inv.calls[0].Payload) != `{"key":"value"}` {
		t.Errorf("invoke payload = %q", inv.calls[0].Payload)
	}
}

// TestFunctionErrorRendered checks that a FunctionError is surfaced in the result view.
func TestFunctionErrorRendered(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}

	c.Modal.Gen = 1
	c.Modal.Phase = PhaseInvoking
	c.Modal.FunctionName = "my-fn"
	c.Modal.ScopeLabel = "test"

	result := InvokeResultMsg{
		Gen: 1,
		Result: awsclient.InvokeResult{
			StatusCode:    200,
			FunctionError: "Handled",
			Payload:       []byte(`{"errorMessage":"oops"}`),
		},
	}
	c.HandleInvokeResult(h, result)
	if c.Modal.Phase != PhaseResult {
		t.Fatalf("phase = %v, want result", c.Modal.Phase)
	}
	view := c.ModalView()
	if !strings.Contains(view, "Handled") {
		t.Errorf("result view missing FunctionError:\n%s", view)
	}
	if !strings.Contains(view, "oops") {
		t.Errorf("result view missing error payload:\n%s", view)
	}
}

// TestLogTailBase64Decoded checks that the base64-decoded log tail is shown.
func TestLogTailBase64Decoded(t *testing.T) {
	tail := "START RequestId: abc\nEND RequestId: abc\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(tail))
	_ = encoded // the real client decodes; our fake already provides the decoded string

	c := testComponent()
	h := &fakeHost{}
	c.Modal.Gen = 1
	c.Modal.Phase = PhaseInvoking
	c.Modal.FunctionName = "fn"
	c.Modal.ScopeLabel = "test"

	c.HandleInvokeResult(h, InvokeResultMsg{
		Gen: 1,
		Result: awsclient.InvokeResult{
			StatusCode: 200,
			Payload:    []byte(`{}`),
			LogTail:    tail,
		},
	})
	view := c.ModalView()
	if !strings.Contains(view, "START RequestId") {
		t.Errorf("result view missing log tail:\n%s", view)
	}
}

// TestStaleResultDropped checks that a result with a mismatched gen is ignored.
func TestStaleResultDropped(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Gen = 5
	c.Modal.Phase = PhaseInvoking

	c.HandleInvokeResult(h, InvokeResultMsg{Gen: 4, Result: awsclient.InvokeResult{StatusCode: 200}})
	if c.Modal.Phase != PhaseInvoking {
		t.Errorf("stale result changed phase to %v", c.Modal.Phase)
	}
	if h.busy {
		t.Error("stale result affected spinner state")
	}
}

// TestAWSErrorParksOnFailedPhase checks that a transport error parks on PhaseFailed.
func TestAWSErrorParksOnFailedPhase(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Gen = 1
	c.Modal.Phase = PhaseInvoking
	c.Modal.FunctionName = "fn"

	c.HandleInvokeResult(h, InvokeResultMsg{Gen: 1, Err: errors.New("AccessDeniedException")})
	if c.Modal.Phase != PhaseFailed {
		t.Fatalf("phase = %v, want failed", c.Modal.Phase)
	}
	view := c.ModalView()
	if !strings.Contains(view, "AccessDeniedException") {
		t.Errorf("failure view missing error:\n%s", view)
	}
	// esc closes.
	c.UpdateModal(h, keyPress("esc"))
	if h.closed != 1 {
		t.Error("esc on failure screen did not close overlay")
	}
}

// TestInvalidJSONReopensEditor checks that a non-JSON editor result re-opens the editor.
func TestInvalidJSONReopensEditor(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Gen = 1
	c.Modal.Phase = PhaseEditor
	path := armEditor(t, c, "not-json")

	cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: path})
	if cmd == nil {
		t.Fatal("invalid JSON must return a reopen command")
	}
	// The phase stays at Editor (editor is being reopened).
	if c.Modal.Phase != PhaseEditor {
		t.Errorf("phase = %v, want editor", c.Modal.Phase)
	}
	// Error annotation must be in the file.
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "valid JSON") {
		t.Errorf("error block missing from annotated file:\n%s", raw)
	}
}

// TestEmptyPayloadCancels checks that an empty payload closes the modal.
func TestEmptyPayloadCancels(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Gen = 1
	c.Modal.Phase = PhaseEditor
	path := armEditor(t, c, "   ")

	cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: path})
	if cmd != nil {
		t.Fatalf("empty payload returned a command: %v", cmd)
	}
	if h.closed != 1 {
		t.Error("empty payload did not close the overlay")
	}
}

// TestStaleEditorCloseDropped checks that a path mismatch drops the close.
func TestStaleEditorCloseDropped(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Gen = 1
	c.Modal.Phase = PhaseEditor
	armEditor(t, c, "live payload")

	cmd := c.HandleEditorClosed(h, EditorClosedMsg{Path: "/tmp/a1s-invoke-bbb.yaml"})
	if cmd != nil {
		t.Fatalf("stale editor close returned a command: %v", cmd)
	}
	if h.closed != 0 {
		t.Error("stale editor close closed the overlay")
	}
	if c.Modal.Phase != PhaseEditor {
		t.Errorf("stale editor close changed phase to %v", c.Modal.Phase)
	}
}

// TestInvocationTypeToggle checks that 't' and 'tab' toggle the invocation type.
func TestInvocationTypeToggle(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Phase = PhaseConfirm
	c.Modal.invoker = &fakeInvoker{}
	c.Modal.payloadBody = `{}`

	if c.Modal.InvocationType != awsclient.InvocationTypeRequestResponse {
		t.Fatalf("default invocation type = %v, want RequestResponse", c.Modal.InvocationType)
	}
	c.UpdateModal(h, keyPress("t"))
	if c.Modal.InvocationType != awsclient.InvocationTypeEvent {
		t.Errorf("after t, type = %v, want Event", c.Modal.InvocationType)
	}
	c.UpdateModal(h, keyPress("tab"))
	if c.Modal.InvocationType != awsclient.InvocationTypeRequestResponse {
		t.Errorf("after tab, type = %v, want RequestResponse", c.Modal.InvocationType)
	}
	// Confirm view names the type.
	view := c.ModalView()
	if !strings.Contains(view, "RequestResponse") {
		t.Errorf("confirm view missing invocation type:\n%s", view)
	}
	if !strings.Contains(view, "side effects run") {
		t.Errorf("confirm view missing danger language:\n%s", view)
	}
}

// TestLogsFromResultFiresMessage checks that 'l' in result view fires LogsFromInvokeMsg.
func TestLogsFromResultFiresMessage(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	c.Modal.Phase = PhaseResult
	c.Modal.FunctionName = "my-function"

	cmd := c.UpdateModal(h, keyPress("l"))
	if cmd == nil {
		t.Fatal("'l' in result view must return a command")
	}
	msg := cmd()
	lm, ok := msg.(LogsFromInvokeMsg)
	if !ok {
		t.Fatalf("cmd returned %T, want LogsFromInvokeMsg", msg)
	}
	if lm.FunctionName != "my-function" {
		t.Errorf("FunctionName = %q, want my-function", lm.FunctionName)
	}
}

// TestReadOnlyGate checks the convention: the app-layer readOnlyGate blocks
// `i` before OpenModal is ever called, so the invoke cluster itself has no
// gate. This test asserts OpenModal succeeds when called directly (the gate
// never fires) and also verifies the temp file path naming matches the cleanup
// sentinel.
func TestTempFileNamingMatchesCleanupSentinel(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	inv := &fakeInvoker{}
	// We can't easily call OpenModal without creating a real file, so do it.
	cmd := c.OpenModal(h, "my-fn", "test scope", inv)
	if cmd == nil {
		t.Fatal("OpenModal returned nil — editor command not issued")
	}
	if c.Modal.editor.Path() == "" {
		t.Fatal("editor path not set after OpenModal")
	}
	if !strings.Contains(filepath.Base(c.Modal.editor.Path()), "a1s-invoke-") {
		t.Errorf("editor path %q does not match naming convention", c.Modal.editor.Path())
	}
	// Cleanup: closeModal removes the temp file.
	path := c.Modal.editor.Path()
	c.closeModal(h)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file %q not removed by closeModal: %v", path, err)
		os.Remove(path)
	}
	if h.closed != 1 {
		t.Error("closeModal did not close the overlay")
	}
}
