package sqs

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/editbuf"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// PollTimeout bounds the ReceiveMessage AWS call. The API's max WaitTimeSeconds
// is 20; we add a margin.
const PollTimeout = 35 * time.Second

// AttrsTimeout bounds the GetQueueAttributes call.
const AttrsTimeout = 10 * time.Second

// MutateTimeout bounds DeleteMessage, SendMessage, and StartMessageMoveTask.
const MutateTimeout = 15 * time.Second

// FetchAttrsCmd fetches the queue's configured attributes so the poll form can
// default the visibility-timeout field (C-6: default = queue's configured timeout).
func FetchAttrsCmd(poller awsclient.SQSPoller, gen int, queueURL string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), AttrsTimeout)
		defer cancel()
		attrs, err := poller.GetQueueAttributes(ctx, queueURL)
		return AttrsFetchedMsg{Gen: gen, Attrs: attrs, Err: err}
	}
}

// PollCmd issues ReceiveMessage. maxMessages is the N-messages bound (1..10).
// waitSeconds is the SQS long-poll duration (0..20). visibilitySeconds is how
// long received messages are hidden from other consumers.
//
// WARNING: ReceiveMessage ALWAYS increments receiveCount on each returned
// message. Even in PEEK mode (where messages are not deleted), each call to
// PollCmd increments the receiveCount. If receiveCount exceeds the queue's
// maxReceiveCount, the message is moved to the DLQ. This side effect is
// documented in the surface and in the confirm-before-consume flow.
func PollCmd(poller awsclient.SQSPoller, gen int, queueURL string, maxMessages, waitSeconds, visibilitySeconds int32) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), PollTimeout)
		defer cancel()
		msgs, err := poller.ReceiveMessages(ctx, queueURL, maxMessages, waitSeconds, visibilitySeconds)
		return PollResultMsg{Gen: gen, Messages: msgs, Err: err}
	}
}

// ConsumeCmd issues DeleteMessage to permanently remove the message. This is
// the CONSUME path: called only after the operator confirms. The receipt handle
// must come from the ReceiveMessage call that produced the message; it is valid
// only while the message's visibility timeout has not elapsed.
func ConsumeCmd(consumer awsclient.SQSConsumer, gen int, queueURL, receiptHandle, messageID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), MutateTimeout)
		defer cancel()
		err := consumer.DeleteMessage(ctx, queueURL, receiptHandle)
		return ConsumeResultMsg{Gen: gen, MessageID: messageID, Err: err}
	}
}

// SendCmd issues SendMessage. For FIFO queues, messageGroupID is required;
// deduplicationID is optional (empty = content-based dedup if enabled).
func SendCmd(sender awsclient.SQSSender, gen int, queueURL, body, messageGroupID, deduplicationID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), MutateTimeout)
		defer cancel()
		err := sender.SendMessage(ctx, queueURL, body, messageGroupID, deduplicationID)
		return SendResultMsg{Gen: gen, Err: err}
	}
}

// RedriveCmd issues StartMessageMoveTask to move messages from the DLQ back
// to its source queue. sourceARN is the DLQ's ARN (required by the API).
func RedriveCmd(redriver awsclient.SQSRedriver, gen int, sourceARN string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), MutateTimeout)
		defer cancel()
		handle, err := redriver.StartMessageMoveTask(ctx, sourceARN)
		return RedriveResultMsg{Gen: gen, TaskHandle: handle, Err: err}
	}
}

// EditorCmd suspends the TUI and opens path in $EDITOR via tea.ExecProcess,
// returning EditorClosedMsg when the editor exits. Mirrors invoke.EditorCmd.
func EditorCmd(path string) tea.Cmd {
	return tea.ExecProcess(editbuf.Command(path), func(err error) tea.Msg {
		return EditorClosedMsg{Path: path, Err: err}
	})
}
