package invoke

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// Phase is the modal's interaction step.
type Phase int

const (
	// PhaseEditor: $EDITOR is open for payload editing. The modal is dormant
	// (overlay may be hidden) while the editor owns the terminal.
	PhaseEditor Phase = iota
	// PhaseConfirm shows the function name, payload size, invocation type, and
	// the danger prompt ("invokes the function — side effects run").
	PhaseConfirm
	// PhaseInvoking waits on lambda:Invoke (spinner active).
	PhaseInvoking
	// PhaseResult shows the invoke outcome: StatusCode, FunctionError, executed
	// version, pretty payload, and the log tail for RequestResponse.
	PhaseResult
	// PhaseFailed shows an AWS-level error (distinct from FunctionError, which
	// is a successful invocation whose function returned an error).
	PhaseFailed
)

// ModalScreen is the invoke modal: editor phase, confirmation, invoking spinner,
// and result/failure display. Async results are matched by Gen (bumped on every
// open/close); the editor exit is matched by the live temp-file path.
type ModalScreen struct {
	Phase Phase
	Gen   int

	// Target identifies the function being invoked.
	FunctionName string
	ScopeLabel   string // origin scope alias + region for display

	// InvocationType is the operator-toggled invocation type (toggled with tab
	// or 't' in the confirm step).
	InvocationType awsclient.InvocationType

	// Editor session state (path-matched for stale-close detection).
	payloadPath string
	payloadBody string // last valid JSON body from the editor

	// Confirm/invoking state.
	invoker awsclient.LambdaInvoker

	// Result state.
	result awsclient.InvokeResult

	// failure holds an AWS-level error (PhaseFailed).
	failure string
	// note is a transient one-line annotation shown at the bottom of the modal.
	note string

	w, h int
}

// NewModalScreen returns a zero-value modal. The phase starts at PhaseEditor
// but OpenModal always resets it before rendering.
func NewModalScreen() ModalScreen {
	return ModalScreen{
		InvocationType: awsclient.InvocationTypeRequestResponse,
	}
}

// SetSize propagates the container dimensions so ModalView can truncate.
func (s *ModalScreen) SetSize(w, h int) {
	s.w, s.h = w, h
}

// OpenModal opens the payload editor for functionName. It writes a `{}` stub
// to a temp file and hands the terminal to $EDITOR immediately.
func (c *Component) OpenModal(h Host, functionName, scopeLabel string, invoker awsclient.LambdaInvoker) tea.Cmd {
	s := &c.Modal
	s.Gen++
	s.Phase = PhaseEditor
	s.FunctionName = functionName
	s.ScopeLabel = scopeLabel
	s.InvocationType = awsclient.InvocationTypeRequestResponse
	s.invoker = invoker
	s.payloadBody = "{}"
	s.payloadPath = ""
	s.result = awsclient.InvokeResult{}
	s.failure = ""
	s.note = ""

	path, err := editbuf.WriteTempFile("invoke", s.payloadBody)
	if err != nil {
		h.SetStatus("⚠ could not create temp file: " + err.Error())
		h.CloseInvokeOverlay()
		return nil
	}
	s.payloadPath = path
	h.SetStatus("")
	return EditorCmd(path)
}

// closeModal tears down: bumps generation so in-flight results drop, clears
// the spinner, removes the temp file, and closes the overlay.
func (c *Component) closeModal(h Host) {
	s := &c.Modal
	s.Gen++
	s.Phase = PhaseEditor
	if s.payloadPath != "" {
		removeIfInvokeTemp(s.payloadPath)
		s.payloadPath = ""
	}
	h.SetBusy(false)
	h.CloseInvokeOverlay()
}

// HandleEditorClosed processes the editor exit for the invoke flow. Stale
// closes (path mismatch) are dropped. On a valid close the body is validated
// as JSON; an invalid body is annotated in the file and the editor is reopened.
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	s := &c.Modal
	// Stale-close detection: path match (the documented exception to
	// generation-based staleness — see docs/ARCHITECTURE.md and messages.go).
	if s.payloadPath == "" || msg.Path != s.payloadPath {
		return nil
	}
	if msg.Err != nil {
		h.SetStatus("⚠ editor failed: " + msg.Err.Error())
		c.closeModal(h)
		return nil
	}
	raw, err := os.ReadFile(msg.Path)
	if err != nil {
		h.SetStatus("⚠ could not read payload file: " + err.Error())
		c.closeModal(h)
		return nil
	}
	body := editbuf.StripErrorBlock(string(raw))
	if strings.TrimSpace(body) == "" {
		c.closeModal(h)
		h.SetStatus("invoke cancelled (empty payload)")
		return nil
	}
	// Validate JSON: the payload must be a valid JSON value.
	var v any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &v); err != nil {
		// Annotate the error and reopen the editor.
		errMsg := "payload must be valid JSON: " + err.Error()
		annotated := editbuf.AnnotateErrors(body, errMsg)
		if writeErr := os.WriteFile(msg.Path, []byte(annotated), 0o600); writeErr != nil {
			h.SetStatus("⚠ could not write payload file: " + writeErr.Error())
			c.closeModal(h)
			return nil
		}
		h.SetStatus("invalid JSON — fix and save")
		return EditorCmd(msg.Path)
	}
	s.payloadBody = strings.TrimSpace(body)
	s.Phase = PhaseConfirm
	s.note = ""
	return nil
}

// UpdateModal routes key messages to the active phase.
func (c *Component) UpdateModal(h Host, msg tea.Msg) tea.Cmd {
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch c.Modal.Phase {
	case PhaseConfirm:
		return c.updateConfirm(h, km)
	case PhaseResult:
		return c.updateResult(h, km)
	case PhaseFailed:
		switch km.String() {
		case "esc", "enter", "n":
			c.closeModal(h)
			h.SetStatus("invoke cancelled")
		}
	case PhaseInvoking:
		switch km.String() {
		case "esc":
			// Generation bump invalidates the in-flight result.
			c.closeModal(h)
			h.SetStatus("invoke cancelled")
		}
	}
	return nil
}

func (c *Component) updateConfirm(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	switch km.String() {
	case "t", "tab":
		// Toggle invocation type.
		if s.InvocationType == awsclient.InvocationTypeRequestResponse {
			s.InvocationType = awsclient.InvocationTypeEvent
		} else {
			s.InvocationType = awsclient.InvocationTypeRequestResponse
		}
	case "y", "enter":
		req := awsclient.InvokeRequest{
			FunctionName:   s.FunctionName,
			Payload:        []byte(s.payloadBody),
			InvocationType: s.InvocationType,
		}
		s.Phase = PhaseInvoking
		s.note = ""
		return tea.Batch(h.SetBusy(true), InvokeCmd(s.invoker, s.Gen, req))
	case "n", "esc":
		c.closeModal(h)
		h.SetStatus("invoke cancelled")
	}
	return nil
}

func (c *Component) updateResult(h Host, km tea.KeyPressMsg) tea.Cmd {
	s := &c.Modal
	if key.Matches(km, c.Session.Keys.Logs) {
		// 'l' from result view: jump to CloudWatch logs for this function.
		// Caller intercepts LogsFromInvokeMsg to open the streams pane.
		return func() tea.Msg {
			return LogsFromInvokeMsg{FunctionName: s.FunctionName}
		}
	}
	switch km.String() {
	case "esc", "enter":
		c.closeModal(h)
		h.SetStatus("")
	}
	return nil
}

// HandleInvokeResult lands the lambda:Invoke outcome. Stale results (gen
// mismatch) are dropped. An AWS-level transport error parks on PhaseFailed.
// A successful call (including FunctionError) parks on PhaseResult.
func (c *Component) HandleInvokeResult(h Host, msg InvokeResultMsg) tea.Cmd {
	s := &c.Modal
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		s.failure = fmt.Sprintf("lambda:Invoke failed: %s", msg.Err.Error())
		s.Phase = PhaseFailed
		return nil
	}
	s.result = msg.Result
	s.Phase = PhaseResult
	s.note = ""
	return nil
}

// ModalHelpBindings reports the modal's live key help for the footer.
func (c *Component) ModalHelpBindings() []key.Binding {
	switch c.Modal.Phase {
	case PhaseConfirm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("t"), key.WithHelp("t/tab", "toggle type")),
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y/enter", "invoke")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n/esc", "cancel")),
		}
	case PhaseResult:
		return []key.Binding{
			key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "logs")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	default:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	}
}

// removeIfInvokeTemp removes the file only if it is a known invoke temp file
// (prefix "a1s-invoke-"). This matches the writeTempFile("invoke", …) pattern
// so cleanup never touches unrelated paths.
func removeIfInvokeTemp(path string) {
	if strings.Contains(path, "a1s-invoke-") {
		_ = os.Remove(path)
	}
}
