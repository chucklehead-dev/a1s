package sqs

// View rendering for the SQS poll surface. Each phase gets its own layout
// section. All rendering is self-contained; the shell calls PollView from its
// overlay render path, which wraps the returned string in a lipgloss border
// via tuimodal.Boxed (cmd/a1s modalBox). Because the border is applied by
// the caller, view functions here must return PLAIN content — no hand-drawn
// ┌─│└ glyphs. First line = modal title, remaining lines = body.
//
// Long content lines (queue URLs, message body summaries) are truncated to
// contentWidth() with an ellipsis so they fit inside the frame without
// overflowing. The footer hint lines are emitted directly after the closing
// border by the wrapper; they appear under the frame.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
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

// contentWidth returns the usable inner width for content lines, derived from
// the PollScreen's known width. Falls back to the modal MaxFrameWidth minus
// border insets (2) when size has not yet been set.
func (s *PollScreen) contentWidth() int {
	return tuimodal.ContentWidth(s.w)
}

// truncLine truncates a single content line to at most maxRunes runes with an
// ellipsis. maxRunes of 0 means "no limit". Uses rune-count as a fast
// approximation (ASCII queue URLs and body summaries need no ANSI-width
// accounting).
func truncLine(line string, maxRunes int) string {
	if maxRunes <= 0 {
		return line
	}
	runes := []rune(line)
	if len(runes) <= maxRunes {
		return line
	}
	// Leave room for the ellipsis character.
	if maxRunes <= 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

// truncValue truncates a value that follows a fixed prefix so that
// prefix+value fits within the content width. If the prefix already exceeds
// the content width the value is returned as-is (the caller clips it).
func (s *PollScreen) truncValue(prefix, value string) string {
	cw := s.contentWidth()
	budget := cw - len([]rune(prefix))
	if budget <= 0 {
		return value
	}
	return truncLine(value, budget)
}

// truncContent truncates a standalone content line (no prefix) to the
// content width.
func (s *PollScreen) truncContent(line string) string {
	return truncLine(line, s.contentWidth())
}

func (c *Component) savePathView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("SQS Save Message\n")
	b.WriteString("\n")
	b.WriteString("Save the selected message body to a local file.\n")
	b.WriteString("\n")
	b.WriteString("Path: " + s.savePrompt.Value() + "▌\n")
	b.WriteString("\n")
	b.WriteString("enter=save  esc=cancel")
	return b.String()
}

func (c *Component) fifoGroupView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("SQS Produce (FIFO)\n")
	b.WriteString("\n")
	b.WriteString("FIFO queue: a MessageGroupId is required for the\n")
	b.WriteString("file body you picked.\n")
	b.WriteString("\n")
	b.WriteString("GroupID: " + s.savePrompt.Value() + "▌\n")
	b.WriteString("\n")
	b.WriteString("enter=send  esc=cancel")
	return b.String()
}

func (c *Component) formView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("SQS Poll\n")
	b.WriteString("\n")
	b.WriteString("Queue: " + s.truncValue("Queue: ", s.QueueURL) + "\n")
	if s.IsFIFO {
		b.WriteString("Type:  FIFO (message ordering preserved per group)\n")
	}
	b.WriteString("\n")
	b.WriteString("⚠  SIDE EFFECT: SQS has no true peek.\n")
	b.WriteString("   ReceiveMessage ALWAYS increments each message's\n")
	b.WriteString("   receiveCount — even in peek mode. If receiveCount\n")
	b.WriteString("   exceeds the queue's maxReceiveCount, the message\n")
	b.WriteString("   moves to the DLQ automatically.\n")
	b.WriteString("\n")
	b.WriteString("Max messages (1-10):   " + s.pollForm.InputView("messages") + "\n")
	b.WriteString("Wait seconds (0-20):   " + s.pollForm.InputView("wait") + "\n")

	visHint := ""
	if s.visibilitySec > 0 {
		visHint = " [queue default: " + strconv.Itoa(int(s.visibilitySec)) + "s]"
	}
	b.WriteString("Visibility timeout:    " + s.pollForm.InputView("visibility") + visHint + "\n")
	b.WriteString("\n")
	b.WriteString("Peek (default):  messages reappear after timeout; receiveCount++ → DLQ risk\n")
	b.WriteString("Consume (x):     select a message in results then press x to delete\n")
	if s.formErr != "" {
		b.WriteString("\n✗ " + s.formErr + "\n")
	}
	b.WriteString("\n")
	b.WriteString("tab/enter=poll  esc=cancel")
	return b.String()
}

func (c *Component) pollingView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("SQS Poll\n")
	b.WriteString("\n")
	b.WriteString("Queue: " + s.truncValue("Queue: ", s.QueueURL) + "\n")
	b.WriteString("\n")
	b.WriteString("Polling for messages…\n")
	b.WriteString("(max " + strconv.Itoa(int(s.maxMessages)) + " messages")
	if s.waitSeconds > 0 {
		b.WriteString(", wait " + strconv.Itoa(int(s.waitSeconds)) + "s long-poll")
	}
	b.WriteString(")\n")
	b.WriteString("\n")
	b.WriteString("esc=cancel")
	return b.String()
}

func (c *Component) resultsView() string {
	s := &c.Poll
	var b strings.Builder
	b.WriteString("SQS Messages\n")
	b.WriteString("\n")
	b.WriteString("Queue: " + s.truncValue("Queue: ", s.QueueURL) + "\n")
	if s.IsFIFO {
		b.WriteString("Type:  FIFO\n")
	}
	b.WriteString(fmt.Sprintf("%d message(s) received  [visibility %ds]\n", len(s.Messages), s.visibilitySec))
	b.WriteString("\n")
	b.WriteString("⚠  receiveCount INCREMENTED — repeated peeking risks DLQ-redrive\n")
	if s.IsFIFO {
		b.WriteString("⚠  FIFO: peeked messages block their group until timeout elapses\n")
	}
	b.WriteString("\n")

	if s.ConfirmKind != ConfirmNone {
		return b.String() + c.confirmView()
	}

	// Message list. The body summary width is the content width minus the
	// per-row prefix ("▶ [N] <msgid> rcv=R  "). We cap at 60 (same as before)
	// and also apply the available content width so long IDs don't push the
	// summary past the frame edge.
	cw := s.contentWidth()
	for i, msg := range s.Messages {
		prefix := "  "
		if i == s.selected {
			prefix = "▶ "
		}
		// prefix(2) + "[N] "(4+digits) + msgid + " rcv=R"(6+digits) + "  "(2) = overhead
		// Use a generous fixed overhead; msgBodySummary already caps at 60.
		summaryCap := 60
		if cw > 0 {
			// Rough overhead: "▶ [10] " = 7, msg ID (up to 36) = 43, " rcv=10" = 7, "  " = 2 → ~52
			overhead := 2 + 4 + len(msg.MessageID) + 2 + len(msg.ReceiveCount) + 4
			if cw-overhead < summaryCap && cw-overhead > 0 {
				summaryCap = cw - overhead
			}
		}
		bodySummary := msgBodySummary(msg.Body, summaryCap)
		rcv := ""
		if msg.ReceiveCount != "" {
			rcv = " rcv=" + msg.ReceiveCount
		}
		line := fmt.Sprintf("%s[%d] %s%s  %s\n", prefix, i+1, msg.MessageID, rcv, bodySummary)
		b.WriteString(line)
	}
	if len(s.Messages) == 0 {
		b.WriteString("(no messages)\n")
	}

	// Detail for selected message.
	if sel := s.SelectedMessage(); sel != nil {
		b.WriteString("\n--- Selected ---\n")
		b.WriteString("MessageID:    " + sel.MessageID + "\n")
		if sel.MessageGroupID != "" {
			b.WriteString("GroupID:      " + sel.MessageGroupID + "\n")
		}
		if sel.MessageDeduplicationID != "" {
			b.WriteString("DedupID:      " + sel.MessageDeduplicationID + "\n")
		}
		if sel.SentTimestamp != "" {
			b.WriteString("SentAt:       " + sel.SentTimestamp + " (epoch ms)\n")
		}
		if sel.ReceiveCount != "" {
			b.WriteString("ReceiveCount: " + sel.ReceiveCount + "  <- DLQ risk if > maxReceiveCount\n")
		}
		b.WriteString("Body:\n")
		bodyLines := strings.Split(sel.Body, "\n")
		for _, bl := range bodyLines {
			b.WriteString("  " + s.truncValue("  ", bl) + "\n")
		}
	}

	// Footer hint — truncated to the content width so it never overflows.
	footer := "↑/↓=select  x=consume  " + c.Session.Keys.Produce.Help().Key + "=produce  U=from file  " +
		c.Session.Keys.Save.Help().Key + "=save body  r=redrive  esc=close"
	b.WriteString("\n")
	b.WriteString(s.truncContent(footer))
	return b.String()
}

func (c *Component) confirmView() string {
	s := &c.Poll
	var b strings.Builder
	switch s.ConfirmKind {
	case ConfirmConsume:
		m := &s.Messages[s.confirmMsgIdx]
		b.WriteString(fmt.Sprintf("⚠  CONSUME (delete) message %s?\n", m.MessageID))
		b.WriteString("   This permanently removes the message from the queue.\n")
		b.WriteString("   ReceiptHandle: " + m.ReceiptHandle[:min(len(m.ReceiptHandle), 40)] + "…\n")
		b.WriteString("\n")
		b.WriteString("y/enter=confirm  n/esc=cancel\n")
	case ConfirmRedrive:
		b.WriteString("⚠  REDRIVE (StartMessageMoveTask) from DLQ:\n")
		b.WriteString("   " + s.truncValue("   ", s.QueueARN) + "\n")
		b.WriteString("   This moves all messages from this DLQ back to the source queue.\n")
		b.WriteString("   The task runs asynchronously; check AWS console for progress.\n")
		b.WriteString("\n")
		b.WriteString("y/enter=confirm  n/esc=cancel\n")
	}
	return b.String()
}

func (c *Component) produceView() string {
	return "SQS Produce\n" +
		"\n" +
		"$EDITOR open — write message body, save, and close"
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
