package sqs

// Async result messages for the SQS poll surface.
//
// All result messages carry Gen so handlers can drop results that arrive
// after the poll was closed or superseded (the standard stale-guard recipe
// from docs/ARCHITECTURE.md — same pattern as invoke.InvokeResultMsg).
//
// EditorClosedMsg uses path-match staleness (the documented exception): the
// overlay may close before the $EDITOR ExecProcess is issued, so a
// generation-based guard would not work.

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// AttrsFetchedMsg delivers the queue attributes fetch result (used to set the
// poll form's visibility-timeout default before the operator submits).
type AttrsFetchedMsg struct {
	Gen   int
	Attrs awsclient.SQSQueueAttributes
	Err   error
}

// PollResultMsg delivers the ReceiveMessage outcome.
type PollResultMsg struct {
	Gen      int
	Messages []awsclient.SQSMessage
	Err      error
}

// ConsumeResultMsg delivers the DeleteMessage outcome for one message.
type ConsumeResultMsg struct {
	Gen       int
	MessageID string
	Err       error
}

// SendResultMsg delivers the SendMessage outcome.
type SendResultMsg struct {
	Gen int
	Err error
}

// RedriveResultMsg delivers the StartMessageMoveTask outcome.
type RedriveResultMsg struct {
	Gen        int
	TaskHandle string
	Err        error
}

// EditorClosedMsg is delivered when the $EDITOR launched for produce
// (SendMessage body editing) exits. Matched against the live produce path.
type EditorClosedMsg struct {
	Path string
	Err  error
}
