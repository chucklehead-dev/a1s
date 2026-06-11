package sqs

// PollScreen is the SQS bounded-poll surface. It drives a state machine
// through four phases:
//
//   PhaseForm     — collect poll parameters (mode, N messages/seconds, visibility)
//   PhasePoll     — waiting on ReceiveMessage (spinner)
//   PhaseResults  — displaying received messages (table + detail + confirm)
//   PhaseProduce  — $EDITOR open for SendMessage body
//
// The confirm sub-state (for CONSUME and REDRIVE) is tracked by confirmTarget.
//
// ⚠ SIDE-EFFECT WARNING — prominently documented here and in the surface view:
//
//  1. ReceiveMessage ALWAYS increments each returned message's ApproximateReceiveCount,
//     even in PEEK mode. There is no side-effect-free peek in SQS.
//  2. When receiveCount exceeds the queue's maxReceiveCount, the message is
//     automatically moved to the DLQ (dead-letter queue). Repeated peeking
//     can trigger DLQ-redrive without any explicit consume.
//  3. For FIFO queues, peeking holds the message group's head invisible for the
//     entire visibility timeout, blocking other consumers from that group.
//
// These are modeled as confirmed by the ReceiveStartsVisibilityTimeout and
// DeleteRemovesMessage invariants in specs/a1s.allium (§ SQS).

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

// Phase is the poll surface's interaction step.
type Phase int

const (
	// PhaseForm: the poll-parameter form is shown.
	PhaseForm Phase = iota
	// PhasePoll: ReceiveMessage is in flight (spinner active).
	PhasePoll
	// PhaseResults: messages are displayed; the operator can view detail,
	// consume, produce, or redrive.
	PhaseResults
	// PhaseProduce: $EDITOR is open for SendMessage body.
	PhaseProduce
)

// ConfirmKind distinguishes which mutation is awaiting confirmation.
type ConfirmKind int

const (
	ConfirmNone    ConfirmKind = iota
	ConfirmConsume             // x: delete the selected message
	ConfirmRedrive             // r: StartMessageMoveTask
)

// PollScreen is the full SQS surface state. Embedded in Component.
type PollScreen struct {
	Phase Phase
	// Gen is bumped on every open/close/refresh so stale async results are dropped.
	Gen int

	// Queue identity (set at open time from the resource row).
	QueueURL string
	QueueARN string // for redrive (StartMessageMoveTask requires source ARN)
	IsFIFO   bool

	// Form state (PhaseForm).
	pollForm      form.Model
	maxMessages   int32  // 1..10
	waitSeconds   int32  // 0..20
	visibilitySec int32  // seconds; -1 = unset (use queue default)
	formErr       string // inline validation error

	// Results state (PhaseResults).
	Messages []awsclient.SQSMessage
	selected int // index into Messages

	// Confirm sub-state. Exported so tests can inspect without reflection.
	ConfirmKind   ConfirmKind
	confirmMsgIdx int // index into Messages for ConfirmConsume

	// Produce state (PhaseProduce + path-matched stale-close).
	producePath string

	// Dimensions for view rendering.
	w, h int
}

// NewPollScreen returns a zero-value PollScreen.
func NewPollScreen() PollScreen {
	return PollScreen{
		maxMessages:  10,
		waitSeconds:  0,
		visibilitySec: -1,
	}
}

// SetSize propagates the container dimensions so PollView can lay out.
func (s *PollScreen) SetSize(w, h int) { s.w, s.h = w, h }

// Focused reports whether any text input in the poll form is focused,
// so the shell can suppress global hotkeys while the operator is typing.
func (s *PollScreen) Focused() bool {
	return s.Phase == PhaseForm && s.pollForm.AnyFocused()
}

// SelectedMessage returns the currently selected message, or nil.
func (s *PollScreen) SelectedMessage() *awsclient.SQSMessage {
	if s.Phase != PhaseResults || len(s.Messages) == 0 {
		return nil
	}
	if s.selected < 0 || s.selected >= len(s.Messages) {
		return nil
	}
	return &s.Messages[s.selected]
}

// OpenPoll opens the poll form for queueURL. It fetches queue attributes first
// so the visibility-timeout default can be pre-filled (C-6 resolved).
func (c *Component) OpenPoll(h Host, queueURL, queueARN string, isFIFO bool) tea.Cmd {
	s := &c.Poll
	s.Gen++
	s.Phase = PhaseForm
	s.QueueURL = queueURL
	s.QueueARN = queueARN
	s.IsFIFO = isFIFO
	s.Messages = nil
	s.selected = 0
	s.ConfirmKind = ConfirmNone
	s.producePath = ""
	s.formErr = ""
	s.maxMessages = 10
	s.waitSeconds = 0
	s.visibilitySec = -1 // will be filled when AttrsFetchedMsg arrives
	s.pollForm = buildPollForm(s.maxMessages, s.waitSeconds, s.visibilitySec)
	h.SetStatus("")
	// Fetch queue attributes to pre-fill visibility-timeout default.
	return FetchAttrsCmd(c.Session.Poller, s.Gen, queueURL)
}

// ClosePoll tears down: bumps generation, clears spinner, closes overlay.
func (c *Component) ClosePoll(h Host) {
	s := &c.Poll
	s.Gen++
	s.Phase = PhaseForm
	s.Messages = nil
	s.ConfirmKind = ConfirmNone
	h.SetBusy(false)
	h.CloseSQSOverlay()
}

// HandleAttrsFetched processes the queue attributes response. If Gen matches
// and no error, updates the visibility-timeout default in the form.
func (c *Component) HandleAttrsFetched(h Host, msg AttrsFetchedMsg) tea.Cmd {
	s := &c.Poll
	if msg.Gen != s.Gen {
		return nil
	}
	if msg.Err != nil {
		// Non-fatal: proceed with the form but note the error.
		s.formErr = "could not fetch queue attributes: " + msg.Err.Error()
		return nil
	}
	s.IsFIFO = msg.Attrs.IsFIFO
	if msg.Attrs.VisibilityTimeout > 0 && s.visibilitySec < 0 {
		s.visibilitySec = int32(msg.Attrs.VisibilityTimeout)
		// Update the visibility field in the form with the fetched default.
		s.pollForm.SetValue("visibility", strconv.Itoa(int(s.visibilitySec)))
	}
	return nil
}

// HandlePollResult processes the ReceiveMessage response.
func (c *Component) HandlePollResult(h Host, msg PollResultMsg) tea.Cmd {
	s := &c.Poll
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		s.Phase = PhaseForm
		h.ShowSQSError("SQS receive failed", msg.Err.Error())
		return nil
	}
	s.Messages = msg.Messages
	s.selected = 0
	s.Phase = PhaseResults
	if len(s.Messages) == 0 {
		h.SetStatus("SQS: no messages received (queue empty or wait timeout)")
	} else {
		n := len(s.Messages)
		// ⚠ DLQ WARNING: receiveCount incremented for each returned message.
		h.SetStatus(fmt.Sprintf(
			"SQS: %d message(s) received — peeked messages are invisible for %ds; receiveCount INCREMENTED (DLQ risk)",
			n, s.visibilitySec,
		))
	}
	return nil
}

// HandleConsumeResult processes the DeleteMessage response.
func (c *Component) HandleConsumeResult(h Host, msg ConsumeResultMsg) tea.Cmd {
	s := &c.Poll
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	s.ConfirmKind = ConfirmNone
	if msg.Err != nil {
		h.ShowSQSError("SQS consume failed", msg.Err.Error())
		return nil
	}
	// Remove the consumed message from the display list.
	filtered := s.Messages[:0]
	for _, m := range s.Messages {
		if m.MessageID != msg.MessageID {
			filtered = append(filtered, m)
		}
	}
	s.Messages = filtered
	if s.selected >= len(s.Messages) {
		s.selected = len(s.Messages) - 1
	}
	if s.selected < 0 {
		s.selected = 0
	}
	h.SetStatus("SQS: message consumed (deleted)")
	return nil
}

// HandleSendResult processes the SendMessage response.
func (c *Component) HandleSendResult(h Host, msg SendResultMsg) tea.Cmd {
	s := &c.Poll
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	if msg.Err != nil {
		h.ShowSQSError("SQS send failed", msg.Err.Error())
		return nil
	}
	h.SetStatus("SQS: message sent")
	return nil
}

// HandleRedriveResult processes the StartMessageMoveTask response.
func (c *Component) HandleRedriveResult(h Host, msg RedriveResultMsg) tea.Cmd {
	s := &c.Poll
	if msg.Gen != s.Gen {
		return nil
	}
	h.SetBusy(false)
	s.ConfirmKind = ConfirmNone
	if msg.Err != nil {
		h.ShowSQSError("SQS redrive failed", msg.Err.Error())
		return nil
	}
	h.SetStatus("SQS: redrive task started — handle: " + msg.TaskHandle)
	return nil
}

// HandleEditorClosed processes the editor exit for the produce flow.
// Stale closes (path mismatch) are dropped.
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	s := &c.Poll
	if s.producePath == "" || msg.Path != s.producePath {
		return nil
	}
	s.producePath = ""
	s.Phase = PhaseResults
	if msg.Err != nil {
		h.SetStatus("SQS produce: editor error — " + msg.Err.Error())
		return nil
	}
	raw, err := os.ReadFile(msg.Path)
	if err != nil {
		h.SetStatus("SQS produce: could not read body file")
		return nil
	}
	body := strings.TrimSpace(editbuf.StripErrorBlock(string(raw)))
	if body == "" {
		h.SetStatus("SQS produce: cancelled (empty body)")
		return nil
	}
	// FIFO: first line starting with "# GroupID:" sets the group ID.
	var groupID, dedupID string
	if s.IsFIFO {
		groupID, dedupID, body = ExtractFIFOMeta(body)
		if groupID == "" {
			h.SetStatus("SQS produce (FIFO): MessageGroupId is required — add '# GroupID: <id>' as the first line")
			return nil
		}
	}
	h.SetBusy(true)
	return tea.Batch(
		h.SetBusy(true),
		SendCmd(c.Session.Sender, s.Gen, s.QueueURL, body, groupID, dedupID),
	)
}

// UpdatePoll routes key messages to the active phase.
func (c *Component) UpdatePoll(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	switch s.Phase {
	case PhaseForm:
		return c.updateForm(h, msg)
	case PhaseResults:
		return c.updateResults(h, msg)
	case PhaseProduce:
		// PhaseProduce is terminal until EditorClosedMsg arrives; key input
		// during produce is unusual (editor owns the terminal) but handled safely.
		return nil
	}
	// PhasePoll: only esc to cancel.
	if km, ok := msg.(tea.KeyPressMsg); ok && km.String() == "esc" {
		c.ClosePoll(h)
		h.SetStatus("SQS poll cancelled")
	}
	return nil
}

func (c *Component) updateForm(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		switch m.String() {
		case "esc":
			c.ClosePoll(h)
			return nil
		case "tab", "shift+tab":
			delta := 1
			if m.String() == "shift+tab" {
				delta = -1
			}
			return s.pollForm.FocusNext(delta)
		case "enter":
			// Submit the form.
			return c.submitForm(h)
		}
		return s.pollForm.Update(msg)
	}
	return s.pollForm.Update(msg)
}

func (c *Component) submitForm(h Host) tea.Cmd {
	s := &c.Poll
	s.formErr = ""

	// Parse max messages.
	nStr := strings.TrimSpace(s.pollForm.Value("messages"))
	if nStr == "" {
		nStr = "10"
	}
	n, err := strconv.Atoi(nStr)
	if err != nil || n < 1 || n > 10 {
		s.formErr = "messages must be 1..10"
		return nil
	}
	s.maxMessages = int32(n)

	// Parse wait seconds.
	wStr := strings.TrimSpace(s.pollForm.Value("wait"))
	if wStr == "" {
		wStr = "0"
	}
	w, err := strconv.Atoi(wStr)
	if err != nil || w < 0 || w > 20 {
		s.formErr = "wait must be 0..20 seconds"
		return nil
	}
	s.waitSeconds = int32(w)

	// Parse visibility timeout.
	vStr := strings.TrimSpace(s.pollForm.Value("visibility"))
	if vStr == "" {
		// Use queue default if we have it, otherwise 30.
		if s.visibilitySec > 0 {
			s.visibilitySec = s.visibilitySec // already set
		} else {
			s.visibilitySec = 30
		}
	} else {
		v, err := strconv.Atoi(vStr)
		if err != nil || v < 1 || v > 43200 {
			s.formErr = "visibility must be 1..43200 seconds"
			return nil
		}
		s.visibilitySec = int32(v)
	}

	s.Phase = PhasePoll
	return tea.Batch(
		h.SetBusy(true),
		PollCmd(c.Session.Poller, s.Gen, s.QueueURL, s.maxMessages, s.waitSeconds, s.visibilitySec),
	)
}

func (c *Component) updateResults(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	if s.ConfirmKind != ConfirmNone {
		return c.updateConfirm(h, msg)
	}
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "esc":
		c.ClosePoll(h)
	case "up", "k":
		if s.selected > 0 {
			s.selected--
		}
	case "down", "j":
		if s.selected < len(s.Messages)-1 {
			s.selected++
		}
	case "x":
		// Consume (delete) — confirm-gated.
		if len(s.Messages) == 0 {
			return nil
		}
		s.ConfirmKind = ConfirmConsume
		s.confirmMsgIdx = s.selected
	case "p":
		// Produce (SendMessage) — open $EDITOR.
		return c.openProduce(h)
	case "r":
		// DLQ redrive — confirm-gated. Only meaningful if this is a DLQ
		// (sourceARN known). Document side-effect.
		if s.QueueARN == "" {
			h.SetStatus("SQS redrive: queue ARN not available (redrive skipped)")
			return nil
		}
		s.ConfirmKind = ConfirmRedrive
	}
	return nil
}

func (c *Component) updateConfirm(h Host, msg tea.Msg) tea.Cmd {
	s := &c.Poll
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "y", "enter":
		switch s.ConfirmKind {
		case ConfirmConsume:
			m := s.Messages[s.confirmMsgIdx]
			s.ConfirmKind = ConfirmNone
			return tea.Batch(
				h.SetBusy(true),
				ConsumeCmd(c.Session.Consumer, s.Gen, s.QueueURL, m.ReceiptHandle, m.MessageID),
			)
		case ConfirmRedrive:
			arn := s.QueueARN
			s.ConfirmKind = ConfirmNone
			return tea.Batch(
				h.SetBusy(true),
				RedriveCmd(c.Session.Redriver, s.Gen, arn),
			)
		}
	case "n", "esc":
		s.ConfirmKind = ConfirmNone
		h.SetStatus("SQS: cancelled")
	}
	return nil
}

func (c *Component) openProduce(h Host) tea.Cmd {
	s := &c.Poll
	stub := "# SQS message body\n"
	if s.IsFIFO {
		stub = "# FIFO queue: add metadata as comments before the body.\n" +
			"# GroupID: <message-group-id>  (required for FIFO)\n" +
			"# DedupID: <dedup-id>           (optional; empty = content-based)\n\n"
	}
	path, err := editbuf.WriteTempFile("sqs-produce", stub)
	if err != nil {
		h.SetStatus("SQS produce: could not create temp file — " + err.Error())
		return nil
	}
	s.producePath = path
	s.Phase = PhaseProduce
	return EditorCmd(path)
}

// HelpBindings reports the surface's live key help for the footer.
func (c *Component) HelpBindings() []key.Binding {
	s := &c.Poll
	switch s.Phase {
	case PhaseForm:
		return []key.Binding{
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "poll")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhasePoll:
		return []key.Binding{
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	case PhaseResults:
		if s.ConfirmKind != ConfirmNone {
			return []key.Binding{
				key.NewBinding(key.WithKeys("y"), key.WithHelp("y/enter", "confirm")),
				key.NewBinding(key.WithKeys("n"), key.WithHelp("n/esc", "cancel")),
			}
		}
		bindings := []key.Binding{
			key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
			key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
			key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "produce")),
			key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "consume")),
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "redrive")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
		return bindings
	}
	return nil
}

// SetFormValue sets a form field value by name. Used in tests to pre-fill
// the poll form without simulating keyboard input.
func (s *PollScreen) SetFormValue(name, value string) {
	s.pollForm.SetValue(name, value)
}

// buildPollForm constructs the poll-parameter form with current defaults.
func buildPollForm(maxMessages, waitSeconds, visibilitySec int32) form.Model {
	visStr := ""
	if visibilitySec > 0 {
		visStr = strconv.Itoa(int(visibilitySec))
	}
	return form.New([]form.FieldSpec{
		{Name: "messages", Placeholder: fmt.Sprintf("max messages (1-10, default %d)", maxMessages)},
		{Name: "wait", Placeholder: fmt.Sprintf("wait seconds (0-20, default %d)", waitSeconds)},
		{Name: "visibility", Placeholder: visStr + " (visibility timeout seconds; default = queue setting)"},
	})
}

// ExtractFIFOMeta parses FIFO metadata comment lines from the body:
//
//	# GroupID: <id>
//	# DedupID: <id>  (optional)
//
// Returns (groupID, dedupID, body-without-meta-comments). Exported for testing.
func ExtractFIFOMeta(body string) (groupID, dedupID, cleanBody string) {
	lines := strings.Split(body, "\n")
	var rest []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "# GroupID:"); ok {
			groupID = strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, "# DedupID:"); ok {
			dedupID = strings.TrimSpace(after)
			continue
		}
		rest = append(rest, line)
	}
	cleanBody = strings.TrimSpace(strings.Join(rest, "\n"))
	return groupID, dedupID, cleanBody
}
