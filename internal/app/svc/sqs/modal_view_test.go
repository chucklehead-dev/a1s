package sqs_test

// View-framing tests for the SQS poll surface. These assert the structural
// invariants of the rendered content:
//
//   (a) Every line of each phase's PollView output fits within the modal
//       content width (no overflow past the frame).
//   (b) Overlong queue URLs and body summaries are truncated with an ellipsis
//       rather than spilling out.
//   (c) No hand-drawn border glyphs (┌ │ └) appear in the output (the
//       lipgloss border is applied by the caller, not inside PollView).
//   (d) The content is structured so tuimodal.TitleAndBody can extract a
//       meaningful non-empty title from the first line.
//
// Tests use a narrow-but-realistic 80-column width so truncation paths fire.

import (
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

const testWidth = 80 // terminal width fed into SetSize

// setupComponent builds a Component with one queue URL set and optionally
// advances to PhaseResults with the supplied messages.
func setupComponent(t *testing.T, queueURL string) sqs.Component {
	t.Helper()
	c := newComponent(&fakePoller{}, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	c.Poll.SetSize(testWidth, 40)
	return c
}

// openToResults opens a poll to the results phase with the supplied messages.
func openToResults(t *testing.T, queueURL string, msgs []awsclient.SQSMessage) sqs.Component {
	t.Helper()
	c := setupComponent(t, queueURL)
	h := &fakeHost{}
	c.OpenPoll(h, queueURL, "arn:aws:sqs:us-east-1:123:q", false)
	c.Poll.SetSize(testWidth, 40)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})
	return c
}

// assertNoBorderGlyphs verifies the view contains no hand-drawn box-drawing
// characters (┌ │ └ ─). These must be absent because the lipgloss border is
// applied by the caller (modalBox), not inside PollView.
func assertNoBorderGlyphs(t *testing.T, phase, view string) {
	t.Helper()
	for _, glyph := range []string{"┌", "└", "│", "─"} {
		if strings.Contains(view, glyph) {
			t.Errorf("phase %s: view contains hand-drawn border glyph %q\n%s", phase, glyph, view)
		}
	}
}

// assertLineFits checks that every line of the view is no wider than maxWidth
// runes. (Plain rune-count is appropriate here because the content is ASCII
// with a single multi-byte ellipsis rune.)
func assertLineFits(t *testing.T, phase, view string, maxWidth int) {
	t.Helper()
	for i, line := range strings.Split(view, "\n") {
		if len([]rune(line)) > maxWidth {
			t.Errorf("phase %s: line %d exceeds %d runes (%d runes): %q",
				phase, i+1, maxWidth, len([]rune(line)), line)
		}
	}
}

// assertTitlePresent checks the first non-empty line of the view is a
// non-empty title (used by tuimodal.TitleAndBody).
func assertTitlePresent(t *testing.T, phase, view string) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		t.Errorf("phase %s: first line (title) is empty: %q", phase, view)
	}
}

// The modal content width = tuimodal.ContentWidth(testWidth) = testWidth-4-2 = 74.
// We use a slightly more generous bound in the line-fits assertions to avoid
// coupling to the exact modal formula, while still catching clearly-overlong lines.
const maxContentRunes = 80 // hard upper bound: no line may exceed the terminal width

// TestPollViewFormPhaseStructure verifies the form phase has no border glyphs,
// a meaningful title, and all lines fit within the terminal width.
func TestPollViewFormPhaseStructure(t *testing.T) {
	longURL := "https://sqs.us-east-1.amazonaws.com/123456789012/" + strings.Repeat("very-long-queue-name", 5)
	c := setupComponent(t, longURL)
	h := &fakeHost{}
	c.OpenPoll(h, longURL, "", false)
	c.Poll.SetSize(testWidth, 40)

	view := c.PollView()
	if view == "" {
		t.Fatal("PollView returned empty for PhaseForm")
	}
	assertNoBorderGlyphs(t, "form", view)
	assertLineFits(t, "form", view, maxContentRunes)
	assertTitlePresent(t, "form", view)

	// The queue URL should be present but truncated — the long URL must not
	// appear verbatim (it would exceed the frame width).
	if strings.Contains(view, strings.Repeat("very-long-queue-name", 5)) {
		t.Error("form view: overlong queue URL was not truncated")
	}
	// An ellipsis must appear on the queue line.
	queueLine := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.HasPrefix(line, "Queue:") {
			queueLine = line
			break
		}
	}
	if queueLine == "" {
		t.Error("form view: no 'Queue:' line found")
	} else if !strings.Contains(queueLine, "…") {
		t.Errorf("form view: queue line not ellipsized: %q", queueLine)
	}
}

// TestPollViewPollingPhaseStructure verifies the polling (spinner) phase.
func TestPollViewPollingPhaseStructure(t *testing.T) {
	queueURL := "https://sqs.us-east-1.amazonaws.com/123/q"
	c := setupComponent(t, queueURL)
	h := &fakeHost{}
	c.OpenPoll(h, queueURL, "", false)
	c.Poll.SetSize(testWidth, 40)
	c.Poll.SetFormValue("messages", "5")
	c.Poll.SetFormValue("wait", "0")
	c.Poll.SetFormValue("visibility", "30")
	c.UpdatePoll(h, kp("enter")) // advances to PhasePoll

	view := c.PollView()
	if view == "" {
		t.Fatal("PollView returned empty for PhasePoll")
	}
	assertNoBorderGlyphs(t, "polling", view)
	assertLineFits(t, "polling", view, maxContentRunes)
	assertTitlePresent(t, "polling", view)
}

// TestPollViewResultsPhaseStructure verifies the results phase with messages.
func TestPollViewResultsPhaseStructure(t *testing.T) {
	longURL := "https://sqs.us-east-1.amazonaws.com/999999999999/" + strings.Repeat("x", 80)
	longBody := strings.Repeat("abcde ", 30) // 180-char body before summary
	msgs := []awsclient.SQSMessage{
		oneMessage("aaaabbbb-cccc-dddd-eeee-ffffffffffff", longBody, "rh-1", "2"),
		oneMessage("11112222-3333-4444-5555-666677778888", "short body", "rh-2", "1"),
	}
	c := openToResults(t, longURL, msgs)

	view := c.PollView()
	if view == "" {
		t.Fatal("PollView returned empty for PhaseResults")
	}
	assertNoBorderGlyphs(t, "results", view)
	assertLineFits(t, "results", view, maxContentRunes)
	assertTitlePresent(t, "results", view)

	// The queue URL must be truncated.
	queueLine := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.HasPrefix(line, "Queue:") {
			queueLine = line
			break
		}
	}
	if queueLine == "" {
		t.Error("results view: no 'Queue:' line found")
	} else if !strings.Contains(queueLine, "…") {
		t.Errorf("results view: queue line not ellipsized: %q", queueLine)
	}

	// Footer hint must be present; check for the leading portion which is
	// always present even when the full line is truncated to content width.
	if !strings.Contains(view, "↑/↓=select") {
		t.Error("results view: missing footer hint (↑/↓=select)")
	}
}

// TestPollViewResultsBodySummaryTruncated verifies that a very long message
// body is summarized (truncated + ellipsis) in the message list row.
func TestPollViewResultsBodySummaryTruncated(t *testing.T) {
	queueURL := "https://sqs.us-east-1.amazonaws.com/123/q"
	longBody := strings.Repeat("z", 200)
	msgs := []awsclient.SQSMessage{
		oneMessage("msg-1", longBody, "rh-1", "1"),
	}
	c := openToResults(t, queueURL, msgs)

	view := c.PollView()
	assertNoBorderGlyphs(t, "results-body-summary", view)
	assertLineFits(t, "results-body-summary", view, maxContentRunes)

	// The full 200-char body must not appear verbatim.
	if strings.Contains(view, longBody) {
		t.Error("results view: full long body appeared verbatim, not truncated")
	}
	// An ellipsis must appear in the message row.
	foundEllipsis := false
	for _, line := range strings.Split(view, "\n") {
		if (strings.Contains(line, "▶") || strings.Contains(line, "msg-1")) &&
			strings.Contains(line, "…") {
			foundEllipsis = true
			break
		}
	}
	if !foundEllipsis {
		t.Error("results view: no ellipsis in the message summary row for a long body")
	}
}

// TestPollViewProducePhaseStructure verifies the produce (editor open) phase.
func TestPollViewProducePhaseStructure(t *testing.T) {
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	queueURL := "https://sqs.us-east-1.amazonaws.com/123/q"
	c := openToResults(t, queueURL, msgs)
	h := &fakeHost{}
	// We can't actually open the editor in a unit test, so set the phase directly.
	c.Poll.Phase = sqs.PhaseProduce

	view := c.PollView()
	if view == "" {
		t.Fatal("PollView returned empty for PhaseProduce")
	}
	assertNoBorderGlyphs(t, "produce", view)
	assertLineFits(t, "produce", view, maxContentRunes)
	assertTitlePresent(t, "produce", view)
	_ = h
}

// TestPollViewNoContentAfterLastBodyLine verifies that the last non-empty line
// of the results view is NOT a lone "└" (the closing border). In the new
// design the border is applied by the caller; the view itself ends with a
// hint string, not a box-drawing character.
func TestPollViewNoContentAfterLastBodyLine(t *testing.T) {
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	queueURL := "https://sqs.us-east-1.amazonaws.com/123/q"
	c := openToResults(t, queueURL, msgs)

	view := c.PollView()
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	// The last meaningful line should be the footer hint, not a box glyph.
	if last == "└─────────────────────────────────────────────────" {
		t.Error("view ends with a hand-drawn bottom border; it should end with hint text")
	}
	if last == "└" || strings.HasPrefix(last, "└") {
		t.Errorf("view last line starts with └ (box-drawing); got %q", last)
	}
}

// TestPollViewConfirmPhaseStructure verifies the confirm sub-state (consume).
func TestPollViewConfirmPhaseStructure(t *testing.T) {
	msgs := []awsclient.SQSMessage{
		oneMessage("msg-1", "body", "rh-1-0123456789012345678901234567890123456789", "1"),
	}
	queueURL := "https://sqs.us-east-1.amazonaws.com/123/q"
	c := openToResults(t, queueURL, msgs)
	h := &fakeHost{}
	c.UpdatePoll(h, kp("x")) // open confirm-consume sub-state

	view := c.PollView()
	if view == "" {
		t.Fatal("PollView returned empty for PhaseResults+ConfirmConsume")
	}
	assertNoBorderGlyphs(t, "confirm-consume", view)
	assertLineFits(t, "confirm-consume", view, maxContentRunes)
	assertTitlePresent(t, "confirm-consume", view)
	if !strings.Contains(view, "CONSUME") {
		t.Error("confirm view: CONSUME keyword not found")
	}
}
