package sqs

// View rendering for the SQS poll surface. Each phase gets its own layout
// section. All rendering is self-contained; the shell calls PollView from its
// overlay render path.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// PollView renders the current poll surface state. Returns "" when the overlay
// is not open (caller should skip rendering).
func (c *Component) PollView() string {
	s := &c.Poll
	if s.QueueURL == "" {
		return ""
	}
	switch s.Phase {
	case PhaseForm:
		return c.formView()
	case PhasePoll:
		return c.pollingView()
	case PhaseResults:
		return c.resultsView()
	case PhaseProduce:
		return c.produceView()
	case PhaseSavePath:
		return c.savePathView()
	case PhaseFIFOGroup:
		return c.fifoGroupView()
	}
	return ""
}

func (c *Component) savePathView() string {
	s := &c.Poll
	return "┌── SQS Save Message ─────────────────────────────\n" +
		"│ Save the selected message body to a local file.\n" +
		"│\n│ Path: " + s.savePrompt.Value() + "▌\n" +
		"└─────────────────────────────────────────────────\n" +
		"  enter=save  esc=cancel"
}

func (c *Component) fifoGroupView() string {
	s := &c.Poll
	return "┌── SQS Produce (FIFO) ───────────────────────────\n" +
		"│ FIFO queue: a MessageGroupId is required for the\n" +
		"│ file body you picked.\n" +
		"│\n│ GroupID: " + s.savePrompt.Value() + "▌\n" +
		"└─────────────────────────────────────────────────\n" +
		"  enter=send  esc=cancel"
}

func (c *Component) formView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("┌── SQS Poll ─────────────────────────────────────\n")
	b.WriteString("│ Queue: " + s.QueueURL + "\n")
	if s.IsFIFO {
		b.WriteString("│ Type:  FIFO (message ordering preserved per group)\n")
	}
	b.WriteString("│\n")
	b.WriteString("│ ⚠  SIDE EFFECT: SQS has no true peek.\n")
	b.WriteString("│    ReceiveMessage ALWAYS increments each message's\n")
	b.WriteString("│    receiveCount — even in peek mode. If receiveCount\n")
	b.WriteString("│    exceeds the queue's maxReceiveCount, the message\n")
	b.WriteString("│    moves to the DLQ automatically.\n")
	b.WriteString("│\n")
	b.WriteString("│ Max messages (1-10):   " + s.pollForm.InputView("messages") + "\n")
	b.WriteString("│ Wait seconds (0-20):   " + s.pollForm.InputView("wait") + "\n")

	visHint := ""
	if s.visibilitySec > 0 {
		visHint = " [queue default: " + strconv.Itoa(int(s.visibilitySec)) + "s]"
	}
	b.WriteString("│ Visibility timeout:    " + s.pollForm.InputView("visibility") + visHint + "\n")
	b.WriteString("│\n")
	b.WriteString("│ Peek (default):  messages reappear after timeout; receiveCount++ → DLQ risk\n")
	b.WriteString("│ Consume (x):     select a message in results then press x to delete\n")
	if s.formErr != "" {
		b.WriteString("│\n│ ✗ " + s.formErr + "\n")
	}
	b.WriteString("└─────────────────────────────────────────────────\n")
	b.WriteString("  tab/enter=poll  esc=cancel")
	return b.String()
}

func (c *Component) pollingView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("┌── SQS Poll ─────────────────────────────────────\n")
	b.WriteString("│ Queue: " + s.QueueURL + "\n")
	b.WriteString("│\n│ Polling for messages…\n")
	b.WriteString("│ (max " + strconv.Itoa(int(s.maxMessages)) + " messages")
	if s.waitSeconds > 0 {
		b.WriteString(", wait " + strconv.Itoa(int(s.waitSeconds)) + "s long-poll")
	}
	b.WriteString(")\n└─────────────────────────────────────────────────\n")
	b.WriteString("  esc=cancel")
	return b.String()
}

func (c *Component) resultsView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("┌── SQS Messages ─────────────────────────────────\n")
	b.WriteString("│ Queue: " + s.QueueURL + "\n")
	if s.IsFIFO {
		b.WriteString("│ Type:  FIFO\n")
	}
	b.WriteString(fmt.Sprintf("│ %d message(s) received  [visibility %ds]\n", len(s.Messages), s.visibilitySec))
	b.WriteString("│\n")
	b.WriteString("│ ⚠  receiveCount INCREMENTED — repeated peeking risks DLQ-redrive\n")
	if s.IsFIFO {
		b.WriteString("│ ⚠  FIFO: peeked messages block their group until timeout elapses\n")
	}
	b.WriteString("│\n")

	if s.ConfirmKind != ConfirmNone {
		return b.String() + c.confirmView()
	}

	for i, msg := range s.Messages {
		prefix := "  "
		if i == s.selected {
			prefix = "▶ "
		}
		bodySummary := msgBodySummary(msg.Body, 60)
		rcv := ""
		if msg.ReceiveCount != "" {
			rcv = " rcv=" + msg.ReceiveCount
		}
		line := fmt.Sprintf("│%s[%d] %s%s  %s\n", prefix, i+1, msg.MessageID, rcv, bodySummary)
		b.WriteString(line)
	}
	if len(s.Messages) == 0 {
		b.WriteString("│ (no messages)\n")
	}

	// Detail for selected message.
	if sel := s.SelectedMessage(); sel != nil {
		b.WriteString("│\n│ ── Selected ──\n")
		b.WriteString("│ MessageID:    " + sel.MessageID + "\n")
		if sel.MessageGroupID != "" {
			b.WriteString("│ GroupID:      " + sel.MessageGroupID + "\n")
		}
		if sel.MessageDeduplicationID != "" {
			b.WriteString("│ DedupID:      " + sel.MessageDeduplicationID + "\n")
		}
		if sel.SentTimestamp != "" {
			b.WriteString("│ SentAt:       " + sel.SentTimestamp + " (epoch ms)\n")
		}
		if sel.ReceiveCount != "" {
			b.WriteString("│ ReceiveCount: " + sel.ReceiveCount + "  ← DLQ risk if > maxReceiveCount\n")
		}
		b.WriteString("│ Body:\n")
		bodyLines := strings.Split(sel.Body, "\n")
		for _, bl := range bodyLines {
			b.WriteString("│   " + bl + "\n")
		}
	}

	b.WriteString("└─────────────────────────────────────────────────\n")
	// The produce/save hints follow the rebindable bindings (produce default
	// '+', save default ctrl+s); U is the cross-mode from-file upload key.
	b.WriteString("  ↑/↓=select  x=consume  " + c.Session.Keys.Produce.Help().Key + "=produce  U=from file  " +
		c.Session.Keys.Save.Help().Key + "=save body  r=redrive  esc=close")
	return b.String()
}

func (c *Component) confirmView() string {
	s := &c.Poll
	var b strings.Builder
	switch s.ConfirmKind {
	case ConfirmConsume:
		m := &s.Messages[s.confirmMsgIdx]
		b.WriteString(fmt.Sprintf("│\n│ ⚠  CONSUME (delete) message %s?\n", m.MessageID))
		b.WriteString("│    This permanently removes the message from the queue.\n")
		b.WriteString("│    ReceiptHandle: " + m.ReceiptHandle[:min(len(m.ReceiptHandle), 40)] + "…\n")
		b.WriteString("│\n│  y/enter=confirm  n/esc=cancel\n")
	case ConfirmRedrive:
		b.WriteString("│\n│ ⚠  REDRIVE (StartMessageMoveTask) from DLQ:\n")
		b.WriteString("│    " + s.QueueARN + "\n")
		b.WriteString("│    This moves all messages from this DLQ back to the source queue.\n")
		b.WriteString("│    The task runs asynchronously; check AWS console for progress.\n")
		b.WriteString("│\n│  y/enter=confirm  n/esc=cancel\n")
	}
	b.WriteString("└─────────────────────────────────────────────────")
	return b.String()
}

func (c *Component) produceView() string {
	return "┌── SQS Produce ──────────────────────────────────\n" +
		"│ $EDITOR open — write message body, save, and close\n" +
		"└─────────────────────────────────────────────────"
}

// msgBodySummary returns the first maxLen characters of the body, collapsed to
// one line and ellipsized.
func msgBodySummary(body string, maxLen int) string {
	body = strings.TrimSpace(body)
	body = strings.ReplaceAll(body, "\n", " ")
	body = strings.ReplaceAll(body, "\t", " ")
	for strings.Contains(body, "  ") {
		body = strings.ReplaceAll(body, "  ", " ")
	}
	if len(body) > maxLen {
		return body[:maxLen] + "…"
	}
	return body
}

// msgBodySummary needs awsclient.SQSMessage — keep the import live.
var _ = awsclient.SQSMessage{}
