package sessions

import (
	"fmt"
	"strconv"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

// Phase is the modal's interaction step.
type Phase int

const (
	// PhasePick chooses the session kind (shell / port forward).
	PhasePick Phase = iota
	// PhasePorts collects local/remote ports for a port forward.
	PhasePorts
	// PhaseConfirm is the y/n confirmation naming instance, role, and kind.
	PhaseConfirm
	// PhaseStarting waits on StartSession.
	PhaseStarting
	// PhaseFailed shows a verify/start failure until dismissed.
	PhaseFailed
)

// Kind is the session type the operator picked.
type Kind int

const (
	KindShell Kind = iota
	KindPortForward
)

// Label is the operator-facing session-kind name.
func (k Kind) Label() string {
	if k == KindPortForward {
		return "port forward"
	}
	return "shell"
}

// Target identifies the instance a session targets, plus the display and
// handoff context resolved app-side from the row's origin scope.
type Target struct {
	InstanceID string
	ScopeLabel string // origin scope alias + region for display
	RoleLabel  string // credential identity ("role @ account (id)")
	Region     string
	// Profile is the source SDK profile name handed to the plugin ("" for
	// non-profile credentials; the plugin uses it only to re-issue
	// StartSession on reconnect).
	Profile string
}

// ModalScreen is the session modal: kind picker, port form, confirmation,
// and the start/handoff tail. Async results are matched by Gen (bumped on
// every open/close); the plugin exit is matched by handoff session id (see
// messages.go).
type ModalScreen struct {
	Phase Phase
	Kind  Kind
	// Gen is the modal generation, the stale-guard discriminator for
	// VerifiedMsg/StartedMsg.
	Gen    int
	Target Target
	Ports  form.Model

	api        awsclient.SSMSessionAPI
	pluginPath string
	verified   bool
	info       awsclient.SSMInstanceInfo
	failure    string
	note       string
	cursor     int
	req        awsclient.SSMStartSessionRequest

	handoffSessionID string
	handoffKind      Kind
	handoffInstance  string

	w, h int
}

func NewModalScreen() ModalScreen {
	return ModalScreen{}
}

func (s *ModalScreen) SetSize(w, h int) {
	s.w, s.h = w, h
	s.Ports.SetWidth(16)
}

// TextEntryFocused reports whether the port form owns typed characters, so
// global single-char hotkeys stay suppressed (read by the overlay registry).
func (s *ModalScreen) TextEntryFocused() bool {
	return s.Phase == PhasePorts && s.Ports.AnyFocused()
}

// OpenModal opens the picker for target and starts the SSM-managed
// verification immediately through the origin-scope client, so the answer is
// usually in before the operator reaches the confirmation step.
func (c *Component) OpenModal(h Host, target Target, api awsclient.SSMSessionAPI, pluginPath string) tea.Cmd {
	s := &c.Modal
	s.Gen++
	s.Phase = PhasePick
	s.Kind = KindShell
	s.Target = target
	s.api = api
	s.pluginPath = pluginPath
	s.verified = false
	s.info = awsclient.SSMInstanceInfo{}
	s.failure = ""
	s.note = ""
	s.cursor = 0
	s.req = awsclient.SSMStartSessionRequest{}
	s.Ports = form.New([]form.FieldSpec{
		{Name: "local", Placeholder: "8080"},
		{Name: "remote", Placeholder: "80"},
	})
	s.Ports.SetValue("local", "8080")
	s.Ports.SetValue("remote", "80")
	s.Ports.Blur()
	s.Ports.SetWidth(16)
	h.SetStatus("")
	return tea.Batch(h.SetBusy(true), VerifyInstanceCmd(api, s.Gen, target.InstanceID))
}

// closeModal is the shared teardown: bump the generation so in-flight
// results drop, clear the spinner, and flip the app overlay closed.
func (c *Component) closeModal(h Host) {
	c.Modal.Gen++
	c.Modal.Phase = PhasePick
	h.SetBusy(false)
	h.CloseSessionOverlay()
}

// UpdateModal routes one message to the modal (the overlay controller).
func (c *Component) UpdateModal(h Host, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		// Non-key messages (e.g. cursor blinks) belong to the port inputs.
		if c.Modal.Phase == PhasePorts {
			return c.Modal.Ports.Update(msg)
		}
		return nil
	}
	switch c.Modal.Phase {
	case PhasePick:
		return c.updatePick(h, km)
	case PhasePorts:
		return c.updatePorts(h, km)
	case PhaseConfirm:
		return c.updateConfirm(h, km)
	case PhaseStarting, PhaseFailed:
		switch km.String() {
		case "esc", "enter", "n":
			c.closeModal(h)
			h.SetStatus("session cancelled")
		}
		return nil
	}
	return nil
}

func (c *Component) updatePick(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	switch km.String() {
	case "up", "k":
		s.cursor = 0
	case "down", "j":
		s.cursor = 1
	case "s":
		return c.chooseKind(KindShell)
	case "p", "f":
		return c.chooseKind(KindPortForward)
	case "enter":
		if s.cursor == 1 {
			return c.chooseKind(KindPortForward)
		}
		return c.chooseKind(KindShell)
	case "esc":
		c.closeModal(h)
		h.SetStatus("session cancelled")
	}
	return nil
}

func (c *Component) chooseKind(kind Kind) tea.Cmd {
	s := &c.Modal
	s.Kind = kind
	s.note = ""
	if kind == KindPortForward {
		s.Phase = PhasePorts
		return s.Ports.Focus("local")
	}
	s.Phase = PhaseConfirm
	return nil
}

func (c *Component) updatePorts(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	switch km.String() {
	case "tab", "down":
		return s.Ports.FocusNext(1)
	case "shift+tab", "up":
		return s.Ports.FocusNext(-1)
	case "enter":
		if _, _, err := s.portValues(); err != nil {
			s.note = "⚠ " + err.Error()
			return nil
		}
		s.note = ""
		s.Ports.Blur()
		s.Phase = PhaseConfirm
		return nil
	case "esc":
		s.note = ""
		s.Ports.Blur()
		s.Phase = PhasePick
		return nil
	}
	return s.Ports.Update(km)
}

func (c *Component) updateConfirm(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	switch km.String() {
	case "y", "enter":
		if s.Phase != PhaseConfirm {
			return nil
		}
		if !s.verified {
			s.note = "still verifying the SSM agent — try again in a moment"
			return nil
		}
		req, err := s.buildRequest()
		if err != nil {
			s.note = "⚠ " + err.Error()
			return nil
		}
		s.req = req
		s.note = ""
		s.Phase = PhaseStarting
		return tea.Batch(h.SetBusy(true), StartSessionCmd(s.api, s.Gen, req))
	case "n", "esc":
		c.closeModal(h)
		h.SetStatus("session cancelled")
	}
	return nil
}

// portValues parses and bounds-checks the form's local/remote ports.
func (s *ModalScreen) portValues() (local, remote int, err error) {
	parse := func(name string) (int, error) {
		n, err := strconv.Atoi(s.Ports.Value(name))
		if err != nil || n < 1 || n > 65535 {
			return 0, fmt.Errorf("%s port must be an integer between 1 and 65535", name)
		}
		return n, nil
	}
	if local, err = parse("local"); err != nil {
		return 0, 0, err
	}
	if remote, err = parse("remote"); err != nil {
		return 0, 0, err
	}
	return local, remote, nil
}

// buildRequest shapes the StartSession request for the picked kind: a bare
// target for the shell (the service launches its default shell document), or
// the AWS-StartPortForwardingSession document with its port parameters.
func (s *ModalScreen) buildRequest() (awsclient.SSMStartSessionRequest, error) {
	req := awsclient.SSMStartSessionRequest{Target: s.Target.InstanceID}
	if s.Kind == KindPortForward {
		local, remote, err := s.portValues()
		if err != nil {
			return awsclient.SSMStartSessionRequest{}, err
		}
		req.DocumentName = PortForwardingDocument
		req.Parameters = map[string][]string{
			"portNumber":      {strconv.Itoa(remote)},
			"localPortNumber": {strconv.Itoa(local)},
		}
	}
	return req, nil
}

// fail parks the modal on the failure screen with an operator-facing reason.
func (s *ModalScreen) fail(reason string) {
	s.Phase = PhaseFailed
	s.failure = reason
}

// HandleVerified lands the DescribeInstanceInformation result: stale
// generations drop; an unmanaged or disconnected instance fails the modal
// with an actionable explanation.
func (c *Component) HandleVerified(h Host, msg VerifiedMsg) tea.Cmd {
	s := &c.Modal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(s.Phase == PhaseStarting)
	if msg.Err != nil {
		s.fail("could not verify SSM management: " + msg.Err.Error())
		return nil
	}
	if !msg.Info.Managed {
		s.fail("instance is not SSM-managed: no SSM instance information record (check the instance profile and SSM agent)")
		return nil
	}
	if msg.Info.PingStatus != "Online" {
		s.fail("SSM agent is not connected (ping status " + msg.Info.PingStatus + ")")
		return nil
	}
	s.verified = true
	s.info = msg.Info
	s.note = ""
	return nil
}

// HandleStarted lands the StartSession result: stale generations drop; on
// success the modal closes and the terminal is handed to
// session-manager-plugin with the AWS-CLI-shaped argv. On failure the modal
// closes and the full error is routed to the app error modal via h.ShowError,
// so a long AWS SDK error is readable rather than truncated in the session
// modal's PhaseFailed view.
func (c *Component) HandleStarted(h Host, msg StartedMsg) tea.Cmd {
	s := &c.Modal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		target := s.Target
		c.closeModal(h)
		h.ShowSessionError("Could not start SSM session", target, msg.Err)
		return nil
	}
	args, err := PluginArgs(msg.Session, s.Target.Region, s.Target.Profile, s.req, awsclient.SSMEndpoint(s.Target.Region))
	if err != nil {
		s.fail("could not build the plugin handoff: " + err.Error())
		return nil
	}
	s.handoffSessionID = msg.Session.SessionID
	s.handoffKind = s.Kind
	s.handoffInstance = s.Target.InstanceID
	pluginPath := s.pluginPath
	c.closeModal(h)
	h.SetStatus(s.handoffKind.Label() + " session " + msg.Session.SessionID + " starting")
	return PluginHandoffCmd(pluginPath, msg.Session.SessionID, args)
}

// HandlePluginExited lands the plugin's exit after the terminal handoff,
// matched by the live handoff's session id (the modal generation has already
// moved — see messages.go).
func (c *Component) HandlePluginExited(h Host, msg PluginExitedMsg) tea.Cmd {
	s := &c.Modal
	if s.handoffSessionID == "" || msg.SessionID != s.handoffSessionID {
		return nil
	}
	kind, instance := s.handoffKind, s.handoffInstance
	s.handoffSessionID = ""
	s.handoffInstance = ""
	if msg.Err != nil {
		h.SetStatus("⚠ " + PluginBinary + " failed: " + msg.Err.Error())
		return nil
	}
	h.SetStatus(kind.Label() + " session ended: " + instance)
	return nil
}

// ModalHelpBindings reports the modal's live key help for the footer.
func (c *Component) ModalHelpBindings() []key.Binding {
	switch c.Modal.Phase {
	case PhasePick:
		return []key.Binding{
			key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "shell")),
			key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "port forward")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhasePorts:
		return []key.Binding{
			keys.FieldSwitch,
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "continue")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		}
	case PhaseConfirm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "start")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")),
		}
	default:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	}
}
