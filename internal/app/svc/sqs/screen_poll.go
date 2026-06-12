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
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
	tuiprompt "github.com/chucklehead-dev/a1s/internal/tui/prompt"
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
	// PhaseSavePath: an inline path prompt is open to save the selected
	// message body to a local file (ctrl+s, a read action).
	PhaseSavePath
	// PhaseFIFOGroup: an inline MessageGroupId prompt is open for a
	// file-produce (U) send to a FIFO queue (the file body carries no
	// metadata comments, so the group id is prompted directly).
	PhaseFIFOGroup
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

	// editor is the shared $EDITOR round-trip for produce (PhaseProduce):
	// temp file, path-matched stale-close, strip, cleanup (editbuf.Flow).
	editor editbuf.Flow

	// savePrompt is the inline single-line prompt shared by the save-path
	// (PhaseSavePath) and FIFO group-id (PhaseFIFOGroup) phases; saveBody is the
	// message body captured when the save prompt opened, fileBody is the picked
	// file's bytes pending a FIFO group id.
	savePrompt tuiprompt.Model
	saveBody   string
	fileBody   string

	// Dimensions for view rendering.
	w, h int
}

// NewPollScreen returns a zero-value PollScreen.
func NewPollScreen() PollScreen {
	return PollScreen{
		maxMessages:   10,
		waitSeconds:   0,
		visibilitySec: -1,
		savePrompt:    tuiprompt.New(),
	}
}

// SetSize propagates the container dimensions so PollView can lay out.
func (s *PollScreen) SetSize(w, h int) { s.w, s.h = w, h }

// Focused reports whether any text input is focused (the poll form or the
// save-path prompt), so the shell can suppress global hotkeys while the
// operator is typing.
func (s *PollScreen) Focused() bool {
	if s.Phase == PhaseSavePath || s.Phase == PhaseFIFOGroup {
		return s.savePrompt.Focused()
	}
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
	s.editor.Abort()
	s.saveBody = ""
	s.fileBody = ""
	s.savePrompt.Blur()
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

// HandleEditorClosed processes the editor exit for the produce flow. Stale
// closes (path mismatch) are dropped by the shared flow's guard; the temp
// file is removed on every matched outcome.
func (c *Component) HandleEditorClosed(h Host, msg EditorClosedMsg) tea.Cmd {
	s := &c.Poll
	// For standard queues, compose StripCommentHeader after StripErrorBlock so
	// the seeded "# SQS message body" stub line is removed before the body
	// reaches AWS. StripCommentHeader strips the leading run of '#'-prefixed
	// and blank lines, stopping at the first real content line — any '#' lines
	// embedded inside the user's message body (not at the top) are preserved.
	// A buffer containing only the stub becomes empty and falls through to the
	// existing empty-body cancel path below.
	//
	// FIFO queues do NOT use StripCommentHeader here: their stub begins with
	// plain comment lines too, but ExtractFIFOMeta (called below) is
	// responsible for stripping the FIFO-specific "# GroupID:" / "# DedupID:"
	// metadata lines. Stripping the header here would discard that metadata
	// before extraction.
	strip := editbuf.StripErrorBlock
	if !s.IsFIFO {
		strip = func(body string) string {
			return editbuf.StripCommentHeader(editbuf.StripErrorBlock(body))
		}
	}
	res := s.editor.Close(msg.Path, msg.Err, strip)
	if res.Kind == editbuf.ResultStale {
		return nil
	}
	s.Phase = PhaseResults
	switch res.Kind {
	case editbuf.ResultEditorErr:
		h.SetStatus("SQS produce: editor error — " + res.Err.Error())
		return nil
	case editbuf.ResultReadErr:
		h.SetStatus("SQS produce: could not read body file")
		return nil
	case editbuf.ResultEmpty:
		h.SetStatus("SQS produce: cancelled (empty body)")
		return nil
	}
	body := strings.TrimSpace(res.Body)
	// FIFO: first line starting with "# GroupID:" sets the group ID.
	var groupID, dedupID string
	if s.IsFIFO {
		groupID, dedupID, body = ExtractFIFOMeta(body)
		if groupID == "" {
			h.SetStatus("SQS produce (FIFO): MessageGroupId is required — add '# GroupID: <id>' as the first line")
			return nil
		}
	}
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
	case PhaseSavePath:
		return c.updateSavePath(h, msg)
	case PhaseFIFOGroup:
		return c.updateFIFOGroup(h, msg)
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
		if s.visibilitySec <= 0 {
			s.visibilitySec = 30
		}
		// else: already set from queue attributes, keep as-is.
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

// updateResults, updateConfirm, openProduce, HelpBindings, buildPollForm,
// ExtractFIFOMeta, and SetFormValue are in screen_poll_update.go (split to
// keep each file within the 500-line structural budget).
