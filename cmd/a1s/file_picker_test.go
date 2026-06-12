package main

// Tests for the shared produce-from-file picker overlay: it routes the picked
// path back to the originating surface, restores the overlay it was opened
// over, and is read-only-gated at each surface's entry.

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// sqsResultsModel parks a model on the SQS poll results over a standard queue.
func sqsResultsModel(t *testing.T, readOnly bool) model {
	t.Helper()
	m := withSession(newTestModel(t))
	m.readOnly = readOnly
	m.overlay = overlaySQSPoll
	m.sqsPoll = sqs.New(sqs.Options{Keys: m.browse.Session.Keys})
	m.sqsPoll.OpenPoll(&m, "https://sqs.us-east-1.amazonaws.com/123/q", "", false)
	m.sqsPoll.HandlePollResult(&m, sqs.PollResultMsg{
		Gen: m.sqsPoll.Poll.Gen,
		Messages: []awsclient.SQSMessage{
			{MessageID: "msg-1", Body: "body", ReceiptHandle: "rh-1"},
		},
	})
	return m
}

func TestSQSUploadOpensPickerAndRestoresOverlay(t *testing.T) {
	m := sqsResultsModel(t, false)
	sqsPollModalAdapter{&m}.update(&m, tea.KeyPressMsg{Code: 'U', Text: "U"})
	if m.overlay != overlayFilePicker {
		t.Fatalf("U should open the shared file picker, overlay=%v", m.overlay)
	}
	if m.filePicker.target != filePickerSQS {
		t.Fatalf("picker target = %v, want filePickerSQS", m.filePicker.target)
	}
	if m.filePicker.prior != overlaySQSPoll {
		t.Fatalf("picker should remember overlaySQSPoll as prior, got %v", m.filePicker.prior)
	}
	// Cancelling restores the SQS poll overlay (not the bare browser).
	m.closeFilePicker()
	if m.overlay != overlaySQSPoll {
		t.Fatalf("closing the picker should restore overlaySQSPoll, got %v", m.overlay)
	}
}

func TestSQSUploadReadOnlyGate(t *testing.T) {
	m := sqsResultsModel(t, true)
	sqsPollModalAdapter{&m}.update(&m, tea.KeyPressMsg{Code: 'U', Text: "U"})
	if m.overlay == overlayFilePicker {
		t.Error("read-only mode must not open the produce-from-file picker")
	}
}
