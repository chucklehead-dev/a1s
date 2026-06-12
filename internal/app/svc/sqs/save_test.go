package sqs_test

// Tests for feature (e): saving the selected SQS message body to a file
// (ctrl+s) and sending a message whose body comes from a picked local file (U,
// via the app-side SendFromFile entry).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ctrlS is the default Save binding key.
func ctrlS() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
}

// openResults polls one queue into PhaseResults with the supplied messages.
func openResults(t *testing.T, c *sqs.Component, h *fakeHost, fifo bool, msgs []awsclient.SQSMessage) {
	t.Helper()
	url := "https://sqs.us-east-1.amazonaws.com/123/q"
	if fifo {
		url += ".fifo"
	}
	c.OpenPoll(h, url, "arn:aws:sqs:us-east-1:123:q", fifo)
	c.HandlePollResult(h, sqs.PollResultMsg{Gen: c.Poll.Gen, Messages: msgs})
}

func TestSaveSelectedMessageWritesFile(t *testing.T) {
	msgs := []awsclient.SQSMessage{
		oneMessage("msg-1", "first body", "rh-1", "1"),
		oneMessage("msg-2", "second body", "rh-2", "1"),
	}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	openResults(t, &c, h, false, msgs)

	// The prompt seeds a default filename; the operator saves it relative to the
	// working directory. Run the save in a temp dir and accept the default.
	dir := t.TempDir()
	t.Chdir(dir)

	// Select the second message, then ctrl+s.
	c.UpdatePoll(h, kp("j"))
	c.UpdatePoll(h, ctrlS())
	if c.Poll.Phase != sqs.PhaseSavePath {
		t.Fatalf("ctrl+s should open the save-path phase, got %v", c.Poll.Phase)
	}
	c.UpdatePoll(h, kp("enter")) // accept the prefilled default filename

	matches, _ := filepath.Glob(filepath.Join(dir, "sqs-message-*.txt"))
	if len(matches) != 1 {
		t.Fatalf("expected one saved file, got %v (status %q)", matches, h.status)
	}
	got, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "second body" {
		t.Fatalf("saved body = %q, want the SELECTED row %q", got, "second body")
	}
	if c.Poll.Phase != sqs.PhaseResults {
		t.Errorf("after save the surface should return to results, got %v", c.Poll.Phase)
	}
}

func TestSaveRefusesOverwrite(t *testing.T) {
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, &fakeSender{}, &fakeRedriver{})
	h := &fakeHost{}
	openResults(t, &c, h, false, msgs)

	dir := t.TempDir()
	t.Chdir(dir)
	// Pre-create a file matching the seeded default name so the accepted prompt
	// targets an existing path.
	const existing = "sqs-message-msg-1.txt"
	if err := os.WriteFile(existing, []byte("KEEP"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	c.UpdatePoll(h, ctrlS())
	c.UpdatePoll(h, kp("enter")) // accept the prefilled (colliding) name

	if got, _ := os.ReadFile(existing); string(got) != "KEEP" {
		t.Fatalf("existing file was clobbered: %q", got)
	}
	if !containsAny(h.status, "save failed", "fail") {
		t.Errorf("overwrite should report a failure status, got %q", h.status)
	}
}

func TestSendFromFileStandardQueue(t *testing.T) {
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	openResults(t, &c, h, false, msgs)

	cmd := c.SendFromFile(h, []byte("payload from file"))
	if cmd == nil {
		t.Fatal("SendFromFile should return a send command for a standard queue")
	}
	drain(cmd) // execute the SendCmd closure
	if len(sender.bodies) != 1 || sender.bodies[0] != "payload from file" {
		t.Fatalf("file body did not reach the sender: %v", sender.bodies)
	}
}

func TestSendFromFileFIFOPromptsForGroupID(t *testing.T) {
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	openResults(t, &c, h, true, msgs)

	c.SendFromFile(h, []byte("fifo payload"))
	if c.Poll.Phase != sqs.PhaseFIFOGroup {
		t.Fatalf("FIFO file-produce should open the group-id prompt, got %v", c.Poll.Phase)
	}
	// Empty group id keeps the prompt open (FIFO requires one).
	c.UpdatePoll(h, kp("enter"))
	if c.Poll.Phase != sqs.PhaseFIFOGroup {
		t.Errorf("blank FIFO group id should keep the prompt open, got %v", c.Poll.Phase)
	}
	if len(sender.bodies) != 0 {
		t.Errorf("nothing should send before a group id is supplied: %v", sender.bodies)
	}
	// Supply a group id and submit.
	for _, r := range "grp-1" {
		c.UpdatePoll(h, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	cmd := c.UpdatePoll(h, kp("enter"))
	drain(cmd)
	if len(sender.bodies) != 1 || sender.bodies[0] != "fifo payload" {
		t.Fatalf("FIFO file body did not reach the sender: %v", sender.bodies)
	}
}

func TestSendFromFileRejectsOversize(t *testing.T) {
	sender := &fakeSender{}
	msgs := []awsclient.SQSMessage{oneMessage("msg-1", "body", "rh-1", "1")}
	c := newComponent(&fakePoller{messages: msgs}, &fakeConsumer{}, sender, &fakeRedriver{})
	h := &fakeHost{}
	openResults(t, &c, h, false, msgs)

	big := make([]byte, sqs.MaxMessageBytes+1)
	c.SendFromFile(h, big)
	if len(sender.bodies) != 0 {
		t.Errorf("oversize file must not send: %v", sender.bodies)
	}
	if !strings.Contains(strings.ToLower(h.status), "256") {
		t.Errorf("oversize file should report the size cap, got %q", h.status)
	}
}

// drain runs a tea.Cmd (and any batched children) so the test sees the AWS-call
// closures execute synchronously.
func drain(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			drain(c)
		}
	}
}
