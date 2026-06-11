package ecs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ─── Fake infrastructure ───────────────────────────────────────────────────

type fakeHost struct {
	status     string
	busy       bool
	closed     int
	errorTitle string
	errorErr   error
}

func (h *fakeHost) SetStatus(s string)     { h.status = s }
func (h *fakeHost) SetBusy(b bool) tea.Cmd { h.busy = b; return nil }
func (h *fakeHost) CloseECSOverlay()       { h.closed++ }
func (h *fakeHost) ShowECSError(title string, _ Target, err error) {
	h.errorTitle = title
	h.errorErr = err
}

// fakeECSAPI is a minimal ECSExecAPI for unit tests.
type fakeECSAPI struct {
	tasks    []awsclient.ECSTaskInfo
	listErr  error
	session  awsclient.SSMSession
	execErr  error
	execReqs []awsclient.ECSExecRequest
}

func (f *fakeECSAPI) ListTasks(_ context.Context, _, _ string) ([]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var arns []string
	for _, t := range f.tasks {
		arns = append(arns, t.TaskARN)
	}
	return arns, nil
}

func (f *fakeECSAPI) DescribeTasks(_ context.Context, _ string, arns []string) ([]awsclient.ECSTaskInfo, error) {
	// Return fixtures matching the given arns.
	var result []awsclient.ECSTaskInfo
	for _, arn := range arns {
		for _, t := range f.tasks {
			if t.TaskARN == arn {
				result = append(result, t)
			}
		}
	}
	return result, nil
}

func (f *fakeECSAPI) ExecuteCommand(_ context.Context, req awsclient.ECSExecRequest) (awsclient.SSMSession, error) {
	f.execReqs = append(f.execReqs, req)
	return f.session, f.execErr
}

// ─── Helpers ───────────────────────────────────────────────────────────────

func testComponent() *Component {
	c := New(Options{Keys: appkeys.Default(), Styles: theme.FromPalette(theme.Default)})
	return &c
}

func testTarget() Target {
	return Target{
		Cluster:     "prod-cluster",
		ServiceName: "api-service",
		ScopeLabel:  "prod us-east-1",
		RoleLabel:   "Admin @ prod (123456789012)",
		Region:      "us-east-1",
		Profile:     "",
	}
}

func singleTaskAPI() *fakeECSAPI {
	return &fakeECSAPI{
		tasks: []awsclient.ECSTaskInfo{
			{
				TaskARN:              "arn:aws:ecs:us-east-1:123456789012:task/prod-cluster/abcdef123456",
				ShortID:              "abcdef123456",
				EnableExecuteCommand: true,
				Containers: []awsclient.ECSContainerInfo{
					{Name: "app", Status: "RUNNING"},
				},
			},
		},
		session: awsclient.SSMSession{
			SessionID:  "ecs-sess-1",
			StreamURL:  "wss://ssmmessages.us-east-1.amazonaws.com/v1/data-channel/ecs-sess-1",
			TokenValue: "mock-token",
		},
	}
}

func keyPress(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		r := []rune(s)[0]
		return tea.KeyPressMsg{Code: r, Text: s}
	}
}

// ─── Tests ─────────────────────────────────────────────────────────────────

// TestSingleTaskSingleContainerSkipsPicker verifies that when there is exactly
// one task with one container, the modal skips the picker and goes directly to
// PhaseConfirm after task resolution.
func TestSingleTaskSingleContainerSkipsPicker(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := singleTaskAPI()

	cmd := c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	if cmd == nil {
		t.Fatal("open must return the resolve command")
	}
	if !h.busy {
		t.Error("open must arm the spinner")
	}
	if c.Modal.Phase != PhaseResolving {
		t.Fatalf("phase = %v, want PhaseResolving after open", c.Modal.Phase)
	}

	// Deliver the task resolution.
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: c.Modal.Gen, Tasks: api.tasks})
	if c.Modal.Phase != PhaseConfirm {
		t.Fatalf("phase = %v, want PhaseConfirm (single task+container skips picker)", c.Modal.Phase)
	}
	if h.busy {
		t.Error("task resolution must clear the spinner")
	}
}

// TestMultipleContainersShowsPicker verifies that two containers prompt the picker.
func TestMultipleContainersShowsPicker(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := &fakeECSAPI{
		tasks: []awsclient.ECSTaskInfo{
			{
				TaskARN:              "arn:aws:ecs:us-east-1:123:task/cluster/task1234567890",
				ShortID:              "task1234567890",
				EnableExecuteCommand: true,
				Containers: []awsclient.ECSContainerInfo{
					{Name: "app", Status: "RUNNING"},
					{Name: "sidecar", Status: "RUNNING"},
				},
			},
		},
		session: awsclient.SSMSession{SessionID: "s2", StreamURL: "wss://x", TokenValue: "t"},
	}

	c.OpenModal(h, testTarget(), api, "/usr/bin/plugin")
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: c.Modal.Gen, Tasks: api.tasks})
	if c.Modal.Phase != PhasePickContainer {
		t.Fatalf("phase = %v, want PhasePickContainer", c.Modal.Phase)
	}

	view := c.ModalView()
	if !strings.Contains(view, "app") || !strings.Contains(view, "sidecar") {
		t.Errorf("picker view missing container names:\n%s", view)
	}

	// Select the second container (sidecar) via down+enter.
	c.UpdateModal(h, keyPress("j"))
	c.UpdateModal(h, keyPress("enter"))
	if c.Modal.Phase != PhaseConfirm {
		t.Fatalf("phase = %v, want PhaseConfirm after container selection", c.Modal.Phase)
	}
	if c.Modal.selCont != 1 {
		t.Errorf("selCont = %d, want 1 (sidecar)", c.Modal.selCont)
	}
}

// TestNoTasksDegrades verifies that zero running tasks produces PhaseNoTasks.
func TestNoTasksDegrades(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}

	c.OpenModal(h, testTarget(), &fakeECSAPI{}, "/usr/bin/plugin")
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: c.Modal.Gen, Tasks: nil})
	if c.Modal.Phase != PhaseNoTasks {
		t.Fatalf("phase = %v, want PhaseNoTasks", c.Modal.Phase)
	}
	view := c.ModalView()
	if !strings.Contains(view, "no running tasks") {
		t.Errorf("view missing 'no running tasks':\n%s", view)
	}
	c.UpdateModal(h, keyPress("esc"))
	if h.closed != 1 {
		t.Error("esc on PhaseNoTasks did not close the overlay")
	}
}

// TestExecDisabledDegrades verifies that tasks without enableExecuteCommand
// produce PhaseExecDisabled.
func TestExecDisabledDegrades(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := &fakeECSAPI{
		tasks: []awsclient.ECSTaskInfo{
			{
				TaskARN:              "arn:aws:ecs:us-east-1:123:task/cluster/abc",
				ShortID:              "abc",
				EnableExecuteCommand: false, // disabled
				Containers:           []awsclient.ECSContainerInfo{{Name: "app", Status: "RUNNING"}},
			},
		},
	}

	c.OpenModal(h, testTarget(), api, "/usr/bin/plugin")
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: c.Modal.Gen, Tasks: api.tasks})
	if c.Modal.Phase != PhaseExecDisabled {
		t.Fatalf("phase = %v, want PhaseExecDisabled", c.Modal.Phase)
	}
	view := c.ModalView()
	if !strings.Contains(view, "execute-command is not enabled") {
		t.Errorf("view missing exec-disabled hint:\n%s", view)
	}
}

// TestConfirmAndHandoff drives the full happy path: confirm → ExecuteCommand
// fires → modal closes → plugin handoff command returned → exit lands status.
func TestConfirmAndHandoff(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := singleTaskAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: c.Modal.Gen, Tasks: api.tasks})
	if c.Modal.Phase != PhaseConfirm {
		t.Fatalf("pre-confirm phase = %v", c.Modal.Phase)
	}

	view := c.ModalView()
	for _, want := range []string{"api-service", "prod-cluster", "abcdef123456", "app", "/bin/sh"} {
		if !strings.Contains(view, want) {
			t.Errorf("confirm view missing %q:\n%s", want, view)
		}
	}

	// Confirm: ExecuteCommand fires.
	execCmd := c.UpdateModal(h, keyPress("y"))
	if execCmd == nil {
		t.Fatal("confirm must return the exec command")
	}
	execCmd() // run the command; the fake records the request

	if len(api.execReqs) != 1 {
		t.Fatalf("ExecuteCommand called %d times, want 1", len(api.execReqs))
	}
	req := api.execReqs[0]
	if req.Cluster != "prod-cluster" {
		t.Errorf("exec cluster = %q, want prod-cluster", req.Cluster)
	}
	if req.Container != "app" {
		t.Errorf("exec container = %q, want app", req.Container)
	}
	if req.Command != ExecCommand {
		t.Errorf("exec command = %q, want %q", req.Command, ExecCommand)
	}

	// Exec started: modal closes, plugin handoff command returned.
	handoffCmd := c.HandleExecStarted(h, ExecStartedMsg{Gen: c.Modal.Gen, Session: api.session})
	if handoffCmd == nil {
		t.Fatal("exec success must return the plugin handoff command")
	}
	if h.closed != 1 {
		t.Errorf("overlay closed %d times, want 1", h.closed)
	}
	if !strings.Contains(h.status, "ecs-sess-1") {
		t.Errorf("status %q does not name the session", h.status)
	}

	// Plugin exit lands the final status.
	c.HandlePluginExited(h, PluginExitedMsg{SessionID: "ecs-sess-1"})
	if !strings.Contains(h.status, "ended") {
		t.Errorf("status %q does not contain 'ended'", h.status)
	}

	// A repeated exit is dropped.
	prevStatus := h.status
	c.HandlePluginExited(h, PluginExitedMsg{SessionID: "ecs-sess-1"})
	if h.status != prevStatus {
		t.Errorf("repeated exit changed status from %q to %q", prevStatus, h.status)
	}
}

// TestExecFailureRoutesToAppErrorModal verifies that an ExecuteCommand failure
// closes the modal and routes to ShowECSError.
func TestExecFailureRoutesToAppErrorModal(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := singleTaskAPI()
	execErr := errors.New("AccessDeniedException: user is not authorized to perform ecs:ExecuteCommand")
	api.execErr = execErr

	c.OpenModal(h, testTarget(), api, "/usr/bin/plugin")
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: c.Modal.Gen, Tasks: api.tasks})
	execCmd := c.UpdateModal(h, keyPress("y"))
	if execCmd != nil {
		execCmd()
	}
	c.HandleExecStarted(h, ExecStartedMsg{Gen: c.Modal.Gen, Err: execErr})

	if h.closed != 1 {
		t.Errorf("overlay closed %d times, want 1", h.closed)
	}
	if h.errorErr == nil {
		t.Fatal("ShowECSError was not called for exec failure")
	}
	if !strings.Contains(h.errorErr.Error(), "AccessDeniedException") {
		t.Errorf("error = %q, want AccessDeniedException forwarded", h.errorErr)
	}
}

// TestStaleResultsAreDropped verifies that results from a closed modal
// generation do not mutate state.
func TestStaleResultsAreDropped(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := singleTaskAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/plugin")
	staleGen := c.Modal.Gen
	c.UpdateModal(h, keyPress("esc"))
	if h.closed != 1 {
		t.Fatal("esc did not close the overlay")
	}

	// Stale TasksResolvedMsg must not change phase.
	c.HandleTasksResolved(h, TasksResolvedMsg{Gen: staleGen, Tasks: api.tasks})
	if c.Modal.Phase != PhaseResolving {
		t.Errorf("stale TasksResolved changed phase to %v", c.Modal.Phase)
	}

	// Stale ExecStartedMsg must not produce a handoff.
	handoff := c.HandleExecStarted(h, ExecStartedMsg{Gen: staleGen, Session: api.session})
	if handoff != nil {
		t.Error("stale ExecStarted produced a handoff command")
	}
}

// TestReadOnlyGateIsDocumented is a compile-time reminder that the Factory in
// cmd/a1s/model_service_actions.go must apply readOnlyGate before calling
// OpenModal. This test just checks the package exports the right type name.
func TestReadOnlyGateIsDocumented(t *testing.T) {
	_ = TargetTypeName
	_ = PluginBinary
	_ = ExecCommand
}

// TestPluginArgsMatchAWSCLIShape verifies the six-element argv envelope is
// identical to the sessions.PluginArgs shape (same plugin, same wire).
func TestPluginArgsMatchAWSCLIShape(t *testing.T) {
	sess := awsclient.SSMSession{SessionID: "ecs-s1", StreamURL: "wss://stream", TokenValue: "tok"}
	args, err := PluginArgs(sess, "us-west-2", "prod-profile",
		"arn:aws:ecs:us-west-2:123:task/cluster/task99",
		"https://ssm.us-west-2.amazonaws.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 6 {
		t.Fatalf("argv length = %d, want 6 (same as sessions.PluginArgs)", len(args))
	}

	var payload map[string]string
	if err := json.Unmarshal([]byte(args[0]), &payload); err != nil {
		t.Fatalf("argv[0] not JSON: %v", err)
	}
	if payload["SessionId"] != "ecs-s1" || payload["TokenValue"] != "tok" {
		t.Errorf("argv[0] payload = %#v", payload)
	}
	if args[1] != "us-west-2" || args[2] != "StartSession" || args[3] != "prod-profile" {
		t.Errorf("argv[1:4] = %v", args[1:4])
	}
	var req map[string]any
	if err := json.Unmarshal([]byte(args[4]), &req); err != nil {
		t.Fatalf("argv[4] not JSON: %v", err)
	}
	if req["Target"] != "arn:aws:ecs:us-west-2:123:task/cluster/task99" {
		t.Errorf("argv[4] Target = %v, want task ARN", req["Target"])
	}
	if args[5] != "https://ssm.us-west-2.amazonaws.com" {
		t.Errorf("argv[5] = %q, want SSM endpoint", args[5])
	}
}

// TestECSShortID verifies ecsShortID handles the new-format ARN.
func TestECSShortID(t *testing.T) {
	cases := []struct {
		arn  string
		want string
	}{
		{"arn:aws:ecs:us-east-1:123:task/my-cluster/abcdef123456", "abcdef123456"},
		{"arn:aws:ecs:us-east-1:123:task/abcdef123456", "abcdef123456"},
		{"longertaskidthantwelve", "idthantwelve"},
		{"short", "short"},
	}
	for _, c := range cases {
		if got := ecsShortID(c.arn); got != c.want {
			t.Errorf("ecsShortID(%q) = %q, want %q", c.arn, got, c.want)
		}
	}
}
