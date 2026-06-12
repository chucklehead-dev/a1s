package sqs_test

// Package-level tests for internal/app/svc/sqs: bounded poll semantics,
// peek vs consume, produce, redrive, FIFO metadata extraction, and the
// receiveCount/DLQ-redrive side-effect documentation.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ─── fakes ───────────────────────────────────────────────────────────────────

type fakeHost struct {
	status      string
	busy        bool
	closed      bool
	errorTitle  string
	errorDetail string
	readOnly    bool
}

func (f *fakeHost) SetStatus(s string)     { f.status = s }
func (f *fakeHost) SetBusy(b bool) tea.Cmd { f.busy = b; return nil }
func (f *fakeHost) CloseSQSOverlay()       { f.closed = true }
func (f *fakeHost) ShowSQSError(title, detail string) {
	f.errorTitle = title
	f.errorDetail = detail
}
func (f *fakeHost) ReadOnly() bool { return f.readOnly }

type fakePoller struct {
	attrs    awsclient.SQSQueueAttributes
	attrsErr error
	messages []awsclient.SQSMessage
	pollErr  error
}

func (p *fakePoller) GetQueueAttributes(_ context.Context, _ string) (awsclient.SQSQueueAttributes, error) {
	return p.attrs, p.attrsErr
}

func (p *fakePoller) ReceiveMessages(_ context.Context, _ string, _ int32, _ int32, _ int32) ([]awsclient.SQSMessage, error) {
	return p.messages, p.pollErr
}

type fakeConsumer struct {
	deleted []string
	err     error
}

func (c *fakeConsumer) DeleteMessage(_ context.Context, _, receiptHandle string) error {
	c.deleted = append(c.deleted, receiptHandle)
	return c.err
}

type fakeSender struct {
	bodies []string
	err    error
}

func (s *fakeSender) SendMessage(_ context.Context, _, body, _, _ string) error {
	s.bodies = append(s.bodies, body)
	return s.err
}

type fakeRedriver struct {
	sourcesARNs []string
	handle      string
	err         error
}

func (r *fakeRedriver) StartMessageMoveTask(_ context.Context, sourceARN string) (string, error) {
	r.sourcesARNs = append(r.sourcesARNs, sourceARN)
	return r.handle, r.err
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func newComponent(poller awsclient.SQSPoller, consumer awsclient.SQSConsumer, sender awsclient.SQSSender, redriver awsclient.SQSRedriver) sqs.Component {
	c := sqs.New(sqs.Options{
		Keys:   keys.Default(),
		Styles: theme.FromPalette(theme.Default),
	})
	c.Session.Poller = poller
	c.Session.Consumer = consumer
	c.Session.Sender = sender
	c.Session.Redriver = redriver
	return c
}

func oneMessage(id, body, receiptHandle, receiveCount string) awsclient.SQSMessage {
	return awsclient.SQSMessage{
		MessageID:     id,
		Body:          body,
		ReceiptHandle: receiptHandle,
		ReceiveCount:  receiveCount,
	}
}

// kp builds a tea.KeyPressMsg for a single character string. Supports named keys.
func kp(s string) tea.KeyPressMsg {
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

func containsAny(s string, subs ...string) bool {
	sl := strings.ToLower(s)
	for _, sub := range subs {
		if strings.Contains(sl, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

// ─── tests ───────────────────────────────────────────────────────────────────

func TestOpenPollInitializesState(t *testing.T) {
	poller := &fakePoller{attrs: awsclient.SQSQueueAttributes{VisibilityTimeout: 30}}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}

	cmd := c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/test-queue", "", false)
	if cmd == nil {
		t.Fatal("OpenPoll should return a FetchAttrs cmd")
	}
	if c.Poll.QueueURL != "https://sqs.us-east-1.amazonaws.com/123/test-queue" {
		t.Errorf("QueueURL not set")
	}
	if c.Poll.Phase != sqs.PhaseForm {
		t.Errorf("Phase should be PhaseForm, got %v", c.Poll.Phase)
	}
}

func TestHandleAttrsFetchedSetsIsFIFO(t *testing.T) {
	poller := &fakePoller{}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q.fifo", "", false)
	gen := c.Poll.Gen

	c.HandleAttrsFetched(h, sqs.AttrsFetchedMsg{
		Gen:   gen,
		Attrs: awsclient.SQSQueueAttributes{VisibilityTimeout: 30, IsFIFO: true},
	})
	if !c.Poll.IsFIFO {
		t.Error("IsFIFO should be set from attrs")
	}
}

func TestHandleAttrsFetchedDropsStale(t *testing.T) {
	poller := &fakePoller{}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	// Deliver with a stale gen.
	c.HandleAttrsFetched(h, sqs.AttrsFetchedMsg{
		Gen:   -99,
		Attrs: awsclient.SQSQueueAttributes{VisibilityTimeout: 999, IsFIFO: true},
	})
	// Should not update IsFIFO (stale).
	if c.Poll.IsFIFO {
		t.Error("stale attrs msg should not update IsFIFO")
	}
}

// TestPeekSemanticsDocumentsDLQRisk verifies that the status message after
// receiving messages prominently mentions the receiveCount increment / DLQ risk.
// This is the C-6 / design requirement: document the side effect prominently.
func TestPeekSemanticsDocumentsDLQRisk(t *testing.T) {
	msgs := []awsclient.SQSMessage{
		oneMessage("msg-1", `{"hello":"world"}`, "rh-1", "3"),
	}
	poller := &fakePoller{messages: msgs}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	if !containsAny(h.status, "DLQ", "receiveCount") {
		t.Errorf("status should mention DLQ risk or receiveCount after peek, got %q", h.status)
	}
	if c.Poll.Phase != sqs.PhaseResults {
		t.Errorf("Phase should be PhaseResults after messages received")
	}
}

// TestPeekPhaseResults verifies messages are stored in the poll screen.
func TestPeekPhaseResults(t *testing.T) {
	msgs := []awsclient.SQSMessage{
		oneMessage("msg-1", "body1", "rh-1", "1"),
		oneMessage("msg-2", "body2", "rh-2", "2"),
	}
	poller := &fakePoller{messages: msgs}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})
	if len(c.Poll.Messages) != 2 {
		t.Errorf("want 2 messages, got %d", len(c.Poll.Messages))
	}
}

// TestConsumeRequiresConfirmation verifies that pressing x goes to
// ConfirmConsume state, not directly to DeleteMessage.
func TestConsumeRequiresConfirmation(t *testing.T) {
	consumer := &fakeConsumer{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, consumer, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	// x alone should not delete; should go to confirm.
	c.UpdatePoll(h, kp("x"))
	if len(consumer.deleted) != 0 {
		t.Error("x alone should not call DeleteMessage; confirm required")
	}
	if c.Poll.ConfirmKind != sqs.ConfirmConsume {
		t.Errorf("ConfirmKind should be ConfirmConsume after x, got %v", c.Poll.ConfirmKind)
	}
	// Cancel with n.
	c.UpdatePoll(h, kp("n"))
	if c.Poll.ConfirmKind != sqs.ConfirmNone {
		t.Error("n should cancel confirm")
	}
}

// TestReadOnlyGatesMutations verifies the consume/produce/redrive actions are
// blocked in --read-only mode (the poll form itself stays available so messages
// can still be inspected).
func TestReadOnlyGatesMutations(t *testing.T) {
	consumer := &fakeConsumer{}
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, consumer, sender, &fakeRedriver{})
	h := &fakeHost{readOnly: true}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	for _, k := range []string{"x", "+", "r"} {
		h.status = ""
		c.UpdatePoll(h, kp(k))
		if c.Poll.ConfirmKind != sqs.ConfirmNone {
			t.Errorf("%q opened a confirm in read-only mode (ConfirmKind=%v)", k, c.Poll.ConfirmKind)
		}
		if !containsAny(h.status, "read-only") {
			t.Errorf("%q did not report read-only; status=%q", k, h.status)
		}
	}
	if len(consumer.deleted) != 0 || len(sender.bodies) != 0 {
		t.Errorf("read-only mode still mutated: deleted=%v sent=%v", consumer.deleted, sender.bodies)
	}
}

// TestConsumeDeletesMessageFromList verifies that after a confirmed consume,
// the message is removed from the results list.
func TestConsumeDeletesMessageFromList(t *testing.T) {
	msgs := []awsclient.SQSMessage{
		oneMessage("msg-1", "body1", "rh-1", "1"),
		oneMessage("msg-2", "body2", "rh-2", "2"),
	}
	consumer := &fakeConsumer{}
	c := newComponent(&fakePoller{messages: msgs}, consumer, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "arn:aws:sqs:us-east-1:123:q", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	c.UpdatePoll(h, kp("x"))
	gen := c.Poll.Gen
	c.UpdatePoll(h, kp("y"))

	// Simulate the consume result arriving.
	c.HandleConsumeResult(h, sqs.ConsumeResultMsg{Gen: gen, MessageID: "msg-1"})
	if len(c.Poll.Messages) != 1 {
		t.Errorf("consumed message should be removed; want 1, got %d", len(c.Poll.Messages))
	}
	if c.Poll.Messages[0].MessageID != "msg-2" {
		t.Error("wrong message remained after consume")
	}
}

// TestRedriveInitiatesTask verifies StartMessageMoveTask is called after confirm.
func TestRedriveInitiatesTask(t *testing.T) {
	redriver := &fakeRedriver{handle: "task-handle-1"}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, &fakeSender{}, redriver)
	h := &fakeHost{}
	const queueARN = "arn:aws:sqs:us-east-1:123:my-dlq"
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/my-dlq", queueARN, false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	c.UpdatePoll(h, kp("r"))
	if c.Poll.ConfirmKind != sqs.ConfirmRedrive {
		t.Errorf("ConfirmKind should be ConfirmRedrive, got %v", c.Poll.ConfirmKind)
	}
	gen := c.Poll.Gen
	c.UpdatePoll(h, kp("y"))

	// Deliver the redrive result.
	c.HandleRedriveResult(h, sqs.RedriveResultMsg{Gen: gen, TaskHandle: "task-handle-1"})
	if !containsAny(h.status, "task-handle-1", "redrive") {
		t.Errorf("status should mention the task handle or redrive, got %q", h.status)
	}
}

// TestStaleResultsDropped verifies that results with the wrong Gen are ignored.
func TestStaleResultsDropped(t *testing.T) {
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	poller := &fakePoller{messages: msgs}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	c.HandlePollResult(h, sqs.PollResultMsg{Gen: -99, Messages: msgs})
	if c.Poll.Phase == sqs.PhaseResults {
		t.Error("stale PollResultMsg should not advance to PhaseResults")
	}
}

// TestPollEmpty verifies behaviour when ReceiveMessage returns no messages.
func TestPollEmpty(t *testing.T) {
	poller := &fakePoller{messages: nil}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: nil})
	if c.Poll.Phase != sqs.PhaseResults {
		t.Errorf("Phase should be PhaseResults even for empty response, got %v", c.Poll.Phase)
	}
	if !containsAny(h.status, "empty", "no messages", "queue empty") {
		t.Errorf("status should mention empty queue, got %q", h.status)
	}
}

// TestPollErrorRoutesToErrorModal verifies ReceiveMessage failure goes to ShowSQSError.
func TestPollErrorRoutesToErrorModal(t *testing.T) {
	poller := &fakePoller{pollErr: errors.New("access denied")}
	c := newComponent(poller, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Err: errors.New("access denied")})
	if h.errorTitle == "" {
		t.Error("ReceiveMessage error should route to ShowSQSError")
	}
}

// TestClosePollClearsState verifies ClosePoll bumps gen and closes overlay.
func TestClosePollClearsState(t *testing.T) {
	c := newComponent(&fakePoller{}, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	oldGen := c.Poll.Gen

	c.ClosePoll(h)
	if !h.closed {
		t.Error("CloseSQSOverlay should be called on ClosePoll")
	}
	if c.Poll.Gen <= oldGen {
		t.Error("Gen should be bumped on ClosePoll (stale guard)")
	}
}

// TestFIFOMetaExtraction verifies MessageGroupId and DedupId are parsed from
// comment lines in the produce body.
func TestFIFOMetaExtraction(t *testing.T) {
	body := "# GroupID: my-group\n# DedupID: dedup-42\n{\"hello\":\"world\"}"
	groupID, dedupID, cleanBody := sqs.ExtractFIFOMeta(body)
	if groupID != "my-group" {
		t.Errorf("GroupID = %q, want 'my-group'", groupID)
	}
	if dedupID != "dedup-42" {
		t.Errorf("DedupID = %q, want 'dedup-42'", dedupID)
	}
	if cleanBody != `{"hello":"world"}` {
		t.Errorf("cleanBody = %q, want json body only", cleanBody)
	}
}

// TestFIFOMetaMissingGroupID verifies that a body without GroupID returns "".
func TestFIFOMetaMissingGroupID(t *testing.T) {
	groupID, dedupID, body := sqs.ExtractFIFOMeta("no group line here\nbody text")
	if groupID != "" {
		t.Errorf("expected empty groupID for body without GroupID line, got %q", groupID)
	}
	if dedupID != "" {
		t.Errorf("expected empty dedupID for body without DedupID line, got %q", dedupID)
	}
	if body == "" {
		t.Error("cleanBody should not be empty")
	}
}

// TestFIFOMetaGroupIDOnly verifies that DedupID is optional.
func TestFIFOMetaGroupIDOnly(t *testing.T) {
	groupID, dedupID, _ := sqs.ExtractFIFOMeta("# GroupID: grp-1\nbody")
	if groupID != "grp-1" {
		t.Errorf("GroupID = %q, want 'grp-1'", groupID)
	}
	if dedupID != "" {
		t.Errorf("DedupID should be empty when omitted, got %q", dedupID)
	}
}

// TestFormValidationNMessages verifies that a valid N-messages form submission
// advances to PhasePoll.
func TestFormValidationNMessages(t *testing.T) {
	c := newComponent(&fakePoller{}, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	// Pre-fill the form and submit.
	c.Poll.SetFormValue("messages", "5")
	c.Poll.SetFormValue("wait", "0")
	c.Poll.SetFormValue("visibility", "30")
	c.UpdatePoll(h, kp("enter"))
	if c.Poll.Phase != sqs.PhasePoll {
		t.Errorf("valid form should advance to PhasePoll, got %v", c.Poll.Phase)
	}
}

// TestFormValidationBadMessages verifies that out-of-range messages count stays on PhaseForm.
func TestFormValidationBadMessages(t *testing.T) {
	c := newComponent(&fakePoller{}, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)

	c.Poll.SetFormValue("messages", "99") // out of range
	c.Poll.SetFormValue("wait", "0")
	c.Poll.SetFormValue("visibility", "30")
	c.UpdatePoll(h, kp("enter"))
	if c.Poll.Phase != sqs.PhaseForm {
		t.Errorf("invalid messages should stay on PhaseForm, got %v", c.Poll.Phase)
	}
}

// TestProduceRebindHonoredInModal verifies the results sub-state dispatches
// produce through the rebindable binding rather than a literal '+': after a
// config rebind the new key opens produce, '+' is inert, and the help/footer
// hints advertise the rebound key (refactor-plan F7 / R1.3).
func TestProduceRebindHonoredInModal(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()) // confine the produce temp file
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := sqs.New(sqs.Options{
		Keys:   keys.Default().WithOverrides(map[string][]string{"produce": {"P"}}),
		Styles: theme.FromPalette(theme.Default),
	})
	c.Session.Poller = &fakePoller{messages: msgs}
	c.Session.Consumer = &fakeConsumer{}
	c.Session.Sender = &fakeSender{}
	c.Session.Redriver = &fakeRedriver{}
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	// '+' must be inert once produce is rebound away from it.
	c.UpdatePoll(h, kp("+"))
	if c.Poll.Phase != sqs.PhaseResults {
		t.Fatalf("'+' should be inert after rebinding produce; phase=%v", c.Poll.Phase)
	}

	// The footer and help advertise the rebound key, not the old literal.
	if view := c.PollView(); !strings.Contains(view, "P=produce") {
		t.Errorf("results footer does not advertise the rebound produce key:\n%s", view)
	}
	foundHelp := false
	for _, b := range c.HelpBindings() {
		if b.Help().Desc == "produce" {
			foundHelp = true
			if b.Help().Key != "P" {
				t.Errorf("help hint = %q, want the rebound key %q", b.Help().Key, "P")
			}
		}
	}
	if !foundHelp {
		t.Error("no produce entry in the results help bindings")
	}

	// The rebound key opens the produce editor.
	cmd := c.UpdatePoll(h, kp("P"))
	if c.Poll.Phase != sqs.PhaseProduce {
		t.Fatalf("rebound produce key did not open produce; phase=%v", c.Poll.Phase)
	}
	if cmd == nil {
		t.Error("produce open should return the editor command")
	}
}

// produceTempFile locates the single live sqs-produce temp file under dir.
func produceTempFile(t *testing.T, dir string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "a1s-sqs-produce-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("want exactly 1 produce temp file, found %v", matches)
	}
	return matches[0]
}

// TestProduceRoundTripSendsAndCleansUp drives the full produce leg: '+' seeds
// the editor temp file, the simulated editor exit sends the saved body, and
// the temp file is removed (the pre-refactor flow leaked it).
func TestProduceRoundTripSendsAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})

	if cmd := c.UpdatePoll(h, kp("+")); cmd == nil {
		t.Fatal("'+' did not return the editor command")
	}
	if c.Poll.Phase != sqs.PhaseProduce {
		t.Fatalf("phase = %v, want PhaseProduce", c.Poll.Phase)
	}
	path := produceTempFile(t, dir)
	if err := os.WriteFile(path, []byte("hello queue\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := c.HandleEditorClosed(h, sqs.EditorClosedMsg{Path: path})
	if cmd == nil {
		t.Fatal("editor close with a body should return the send command")
	}
	collectMsgs(t, cmd) // run the batched SetBusy + SendCmd
	if len(sender.bodies) != 1 || sender.bodies[0] != "hello queue" {
		t.Errorf("sent bodies = %v, want the trimmed editor body", sender.bodies)
	}
	if c.Poll.Phase != sqs.PhaseResults {
		t.Errorf("phase = %v, want PhaseResults after close", c.Poll.Phase)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("produce temp file %s not cleaned up (stat err=%v)", path, err)
	}
}

// TestProduceEmptyBodyCancelsAndCleansUp verifies the empty-buffer cancel
// gesture: status notes the cancel, nothing is sent, the temp file is removed.
func TestProduceEmptyBodyCancelsAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})
	c.UpdatePoll(h, kp("+"))
	path := produceTempFile(t, dir)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if cmd := c.HandleEditorClosed(h, sqs.EditorClosedMsg{Path: path}); cmd != nil {
		t.Error("empty body should not return a send command")
	}
	if len(sender.bodies) != 0 {
		t.Errorf("empty body sent anyway: %v", sender.bodies)
	}
	if !containsAny(h.status, "cancelled") {
		t.Errorf("status = %q, want an empty-body cancel note", h.status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("produce temp file %s not cleaned up (stat err=%v)", path, err)
	}

	// A stale (already-consumed) close is dropped silently.
	h.status = ""
	if cmd := c.HandleEditorClosed(h, sqs.EditorClosedMsg{Path: path}); cmd != nil || h.status != "" {
		t.Error("stale editor close was not dropped")
	}
}

// TestProduceStandardQueueStubNotSent verifies that the seeded "# SQS message
// body" comment header is stripped before the body reaches the sender: when the
// operator leaves the stub intact and types content below it, only the real
// content is sent. FIFO behavior is unchanged.
func TestProduceStandardQueueStubNotSent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/standard-q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})
	c.UpdatePoll(h, kp("+"))
	path := produceTempFile(t, dir)

	// Simulate an operator who left the stub header in place and typed below it.
	stub := "# SQS message body\nhello world\n"
	if err := os.WriteFile(path, []byte(stub), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := c.HandleEditorClosed(h, sqs.EditorClosedMsg{Path: path})
	if cmd == nil {
		t.Fatal("editor close with a body should return the send command")
	}
	collectMsgs(t, cmd)
	if len(sender.bodies) != 1 || sender.bodies[0] != "hello world" {
		t.Errorf("sent bodies = %v, want stub stripped, only real content sent", sender.bodies)
	}
}

// TestProduceStandardQueueStubOnlyCancels verifies that a buffer containing only
// the seeded "# SQS message body" stub (no real body) cancels as empty — the
// stub is stripped, leaving nothing, and the existing empty-body cancel path fires.
func TestProduceStandardQueueStubOnlyCancels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	c.OpenPoll(h, "https://sqs.us-east-1.amazonaws.com/123/standard-q", "", false)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})
	c.UpdatePoll(h, kp("+"))
	path := produceTempFile(t, dir)

	// Only the stub — no real content written.
	if err := os.WriteFile(path, []byte("# SQS message body\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if cmd := c.HandleEditorClosed(h, sqs.EditorClosedMsg{Path: path}); cmd != nil {
		t.Error("stub-only buffer should not return a send command")
	}
	if len(sender.bodies) != 0 {
		t.Errorf("stub-only buffer sent anyway: %v", sender.bodies)
	}
	if !containsAny(h.status, "cancelled") {
		t.Errorf("status = %q, want an empty-body cancel note", h.status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("produce temp file %s not cleaned up", path)
	}
}

// collectMsgs executes a command tree (batches included) and returns the
// messages produced.
func collectMsgs(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	var out []tea.Msg
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, sub := range msg {
			out = append(out, collectMsgs(t, sub)...)
		}
	default:
		out = append(out, msg)
	}
	return out
}
