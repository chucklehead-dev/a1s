package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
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
	status     string
	busy       bool
	closed     int
	errorTitle string
	errorErr   error
}

func (h *fakeHost) SetStatus(status string) { h.status = status }
func (h *fakeHost) SetBusy(busy bool) tea.Cmd {
	h.busy = busy
	return nil
}
func (h *fakeHost) CloseSessionOverlay() { h.closed++ }
func (h *fakeHost) ShowSessionError(title string, _ Target, err error) {
	h.errorTitle = title
	h.errorErr = err
}

type fakeAPI struct {
	info     awsclient.SSMInstanceInfo
	infoErr  error
	session  awsclient.SSMSession
	startErr error
	started  []awsclient.SSMStartSessionRequest
}

func (f *fakeAPI) DescribeInstanceInformation(_ context.Context, instanceID string) (awsclient.SSMInstanceInfo, error) {
	if f.infoErr != nil {
		return awsclient.SSMInstanceInfo{}, f.infoErr
	}
	info := f.info
	info.InstanceID = instanceID
	return info, nil
}

func (f *fakeAPI) StartSession(_ context.Context, req awsclient.SSMStartSessionRequest) (awsclient.SSMSession, error) {
	f.started = append(f.started, req)
	return f.session, f.startErr
}

func testComponent() *Component {
	c := New(Options{Keys: appkeys.Default(), Styles: theme.FromPalette(theme.Default)})
	return &c
}

func testTarget() Target {
	return Target{
		InstanceID: "i-0abc",
		ScopeLabel: "dev us-east-1",
		RoleLabel:  "Admin @ dev (111111111111)",
		Region:     "us-east-1",
	}
}

func onlineAPI() *fakeAPI {
	return &fakeAPI{
		info:    awsclient.SSMInstanceInfo{Managed: true, PingStatus: "Online", PlatformName: "Amazon Linux"},
		session: awsclient.SSMSession{SessionID: "sess-1", StreamURL: "wss://x", TokenValue: "tok"},
	}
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

// verify drives the open-time verification result into the modal.
func verify(t *testing.T, c *Component, h Host, api *fakeAPI) {
	t.Helper()
	c.HandleVerified(h, VerifiedMsg{Gen: c.Modal.Gen, Info: api.info, Err: api.infoErr})
}

func TestShellFlowConfirmsAndHandsOff(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()

	cmd := c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	if cmd == nil {
		t.Fatal("open must return the verify command batch")
	}
	if !h.busy {
		t.Error("open must arm the spinner for verification")
	}
	verify(t, c, h, api)
	if h.busy {
		t.Error("verification completion must clear the spinner")
	}

	// Pick shell.
	if cmd := c.UpdateModal(h, keyPress("s")); cmd != nil {
		t.Fatalf("picking shell returned a command: %v", cmd)
	}
	if c.Modal.Phase != PhaseConfirm || c.Modal.Kind != KindShell {
		t.Fatalf("phase/kind = %v/%v, want confirm/shell", c.Modal.Phase, c.Modal.Kind)
	}

	// Confirm: StartSession fires.
	if cmd := c.UpdateModal(h, keyPress("y")); cmd == nil {
		t.Fatal("confirm must return the start command")
	} else {
		cmd() // run the command; the fake records the request
	}
	if len(api.started) != 1 {
		t.Fatalf("StartSession called %d times, want 1", len(api.started))
	}
	want := awsclient.SSMStartSessionRequest{Target: "i-0abc"}
	if !reflect.DeepEqual(api.started[0], want) {
		t.Errorf("shell request = %#v, want bare target %#v", api.started[0], want)
	}

	// Started: modal closes, plugin handoff command returned.
	cmd = c.HandleStarted(h, StartedMsg{Gen: c.Modal.Gen, Session: api.session})
	if cmd == nil {
		t.Fatal("start success must return the plugin handoff command")
	}
	if h.closed != 1 {
		t.Errorf("overlay closed %d times, want 1", h.closed)
	}
	if !strings.Contains(h.status, "sess-1") {
		t.Errorf("status %q does not name the session", h.status)
	}

	// Plugin exit lands the final status, matched by session id.
	c.HandlePluginExited(h, PluginExitedMsg{SessionID: "sess-1"})
	if want := "shell session ended: i-0abc"; h.status != want {
		t.Errorf("status = %q, want %q", h.status, want)
	}
	// A repeated/foreign exit is dropped.
	h.status = ""
	c.HandlePluginExited(h, PluginExitedMsg{SessionID: "sess-1"})
	if h.status != "" {
		t.Errorf("stale plugin exit set status %q", h.status)
	}
}

func TestPortForwardFlowCollectsPortsAndShapesRequest(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	verify(t, c, h, api)

	c.UpdateModal(h, keyPress("p"))
	if c.Modal.Phase != PhasePorts {
		t.Fatalf("phase = %v, want ports", c.Modal.Phase)
	}
	if !c.Modal.TextEntryFocused() {
		t.Error("port form must report text-entry focus (hotkey suppression)")
	}

	// Defaults submit as-is: local 8080 → remote 80.
	c.UpdateModal(h, keyPress("enter"))
	if c.Modal.Phase != PhaseConfirm {
		t.Fatalf("phase = %v, want confirm", c.Modal.Phase)
	}
	if cmd := c.UpdateModal(h, keyPress("y")); cmd == nil {
		t.Fatal("confirm must return the start command")
	} else {
		cmd()
	}
	want := awsclient.SSMStartSessionRequest{
		Target:       "i-0abc",
		DocumentName: PortForwardingDocument,
		Parameters: map[string][]string{
			"portNumber":      {"80"},
			"localPortNumber": {"8080"},
		},
	}
	if !reflect.DeepEqual(api.started[0], want) {
		t.Errorf("port-forward request = %#v, want %#v", api.started[0], want)
	}
}

func TestPortFormRejectsInvalidPorts(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	verify(t, c, h, api)
	c.UpdateModal(h, keyPress("p"))
	c.Modal.Ports.SetValue("local", "not-a-port")

	c.UpdateModal(h, keyPress("enter"))
	if c.Modal.Phase != PhasePorts {
		t.Fatalf("invalid port advanced the phase to %v", c.Modal.Phase)
	}
	if !strings.Contains(c.ModalView(), "must be an integer") {
		t.Error("the modal does not surface the port validation note")
	}

	c.Modal.Ports.SetValue("local", "70000")
	c.UpdateModal(h, keyPress("enter"))
	if c.Modal.Phase != PhasePorts {
		t.Fatal("out-of-range port advanced the phase")
	}
}

func TestConfirmBeforeVerificationNoOps(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	c.UpdateModal(h, keyPress("s"))
	if cmd := c.UpdateModal(h, keyPress("y")); cmd != nil {
		t.Fatal("confirm before verification must not start a session")
	}
	if len(api.started) != 0 {
		t.Fatal("StartSession was called before verification")
	}
	if !strings.Contains(c.ModalView(), "still verifying") {
		t.Error("the modal does not explain the verification wait")
	}
}

func TestUnmanagedInstanceFailsModal(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := &fakeAPI{info: awsclient.SSMInstanceInfo{Managed: false}}

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	verify(t, c, h, api)
	if c.Modal.Phase != PhaseFailed {
		t.Fatalf("phase = %v, want failed", c.Modal.Phase)
	}
	if !strings.Contains(c.ModalView(), "not SSM-managed") {
		t.Error("failure view does not explain the unmanaged instance")
	}
	// esc closes.
	c.UpdateModal(h, keyPress("esc"))
	if h.closed != 1 {
		t.Error("esc on the failure screen did not close the overlay")
	}
}

func TestDisconnectedAgentFailsModal(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := &fakeAPI{info: awsclient.SSMInstanceInfo{Managed: true, PingStatus: "ConnectionLost"}}

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	verify(t, c, h, api)
	if c.Modal.Phase != PhaseFailed {
		t.Fatalf("phase = %v, want failed", c.Modal.Phase)
	}
	if !strings.Contains(c.ModalView(), "ConnectionLost") {
		t.Error("failure view does not name the ping status")
	}
}

func TestStaleResultsAreDropped(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	staleGen := c.Modal.Gen
	// Close (esc from the picker) bumps the generation.
	c.UpdateModal(h, keyPress("esc"))
	if h.closed != 1 {
		t.Fatal("esc did not close the overlay")
	}

	c.HandleVerified(h, VerifiedMsg{Gen: staleGen, Info: api.info})
	if c.Modal.verified {
		t.Error("a stale VerifiedMsg mutated the modal")
	}
	if cmd := c.HandleStarted(h, StartedMsg{Gen: staleGen, Session: api.session}); cmd != nil {
		t.Error("a stale StartedMsg produced a handoff command")
	}

	// Reopen: the prior generation's results must still be stale.
	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	c.HandleVerified(h, VerifiedMsg{Gen: staleGen, Err: errors.New("boom")})
	if c.Modal.Phase == PhaseFailed {
		t.Error("a stale error failed the reopened modal")
	}
}

func TestStartFailureRoutesToAppErrorModal(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()
	api.startErr = errors.New("AccessDeniedException: user is not authorized to perform: ssm:StartSession")

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	verify(t, c, h, api)
	c.UpdateModal(h, keyPress("s"))
	if cmd := c.UpdateModal(h, keyPress("y")); cmd != nil {
		cmd()
	}
	if cmd := c.HandleStarted(h, StartedMsg{Gen: c.Modal.Gen, Err: api.startErr}); cmd != nil {
		t.Error("a failed start produced a handoff command")
	}
	// The modal closes so the operator returns to the resource table.
	if h.closed != 1 {
		t.Errorf("overlay closed %d times, want 1 (modal must close on start failure)", h.closed)
	}
	// The full error is routed to the app error modal, not the session modal.
	if h.errorErr == nil {
		t.Fatal("ShowError was not called for a start failure")
	}
	if !strings.Contains(h.errorErr.Error(), "AccessDeniedException") {
		t.Errorf("error = %q, want the AccessDeniedException forwarded", h.errorErr)
	}
	if !strings.Contains(h.errorTitle, "SSM") {
		t.Errorf("error title = %q, want SSM in title", h.errorTitle)
	}
	if h.busy {
		t.Error("a failed start left the spinner armed")
	}
}

func TestPluginArgsMirrorTheAWSCLI(t *testing.T) {
	session := awsclient.SSMSession{SessionID: "sid", StreamURL: "wss://stream", TokenValue: "tok"}
	req := awsclient.SSMStartSessionRequest{
		Target:       "i-0abc",
		DocumentName: PortForwardingDocument,
		Parameters:   map[string][]string{"portNumber": {"80"}, "localPortNumber": {"8080"}},
	}
	args, err := PluginArgs(session, "eu-west-1", "dev-profile", req, "https://ssm.eu-west-1.amazonaws.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 6 {
		t.Fatalf("argv length = %d, want the CLI's 6", len(args))
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(args[0]), &payload); err != nil {
		t.Fatalf("argv[0] is not JSON: %v", err)
	}
	if payload["SessionId"] != "sid" || payload["TokenValue"] != "tok" || payload["StreamUrl"] != "wss://stream" {
		t.Errorf("argv[0] payload = %#v", payload)
	}
	if args[1] != "eu-west-1" || args[2] != "StartSession" || args[3] != "dev-profile" {
		t.Errorf("argv[1:4] = %v", args[1:4])
	}
	var request map[string]any
	if err := json.Unmarshal([]byte(args[4]), &request); err != nil {
		t.Fatalf("argv[4] is not JSON: %v", err)
	}
	if request["Target"] != "i-0abc" || request["DocumentName"] != PortForwardingDocument {
		t.Errorf("argv[4] request = %#v", request)
	}
	if args[5] != "https://ssm.eu-west-1.amazonaws.com" {
		t.Errorf("argv[5] = %q, want the SSM endpoint", args[5])
	}

	// A shell request omits the optional fields entirely (the CLI marshals
	// only what it sent).
	shellArgs, err := PluginArgs(session, "eu-west-1", "", awsclient.SSMStartSessionRequest{Target: "i-0abc"}, "https://e")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(shellArgs[4], "DocumentName") || strings.Contains(shellArgs[4], "Parameters") {
		t.Errorf("shell argv[4] = %q, want optional fields omitted", shellArgs[4])
	}
	if shellArgs[3] != "" {
		t.Errorf("profile argv[3] = %q, want empty for non-profile credentials", shellArgs[3])
	}
}

func TestModalViewNamesInstanceRoleAndKind(t *testing.T) {
	c := testComponent()
	h := &fakeHost{}
	api := onlineAPI()

	c.OpenModal(h, testTarget(), api, "/usr/bin/session-manager-plugin")
	verify(t, c, h, api)
	c.UpdateModal(h, keyPress("s"))

	view := c.ModalView()
	for _, want := range []string{"i-0abc", "Admin @ dev (111111111111)", "shell", "dev us-east-1", "Online"} {
		if !strings.Contains(view, want) {
			t.Errorf("confirm view missing %q:\n%s", want, view)
		}
	}
}
