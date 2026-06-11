package awsclient

// SQS polling seam: the operations the svc/sqs cluster issues.
// Interface is narrow — only what the poll, consume, send, and redrive flows
// need. Keys and shapes are derived from the generated aws-sdk-go-v2 types;
// the Smithy fidelity gate is the real-sqs-client round-trips in
// internal/testworld/mock_sqs_test.go.

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// SQSMessage is one received SQS message, translated from the SDK wire shape.
// ReceiptHandle is required for DeleteMessage (consume). The message is
// invisible to other consumers until its visibility deadline; ReceiveCount
// tracks how many times ReceiveMessage has returned it — a high count means
// processing failures; when it exceeds the queue's maxReceiveCount the
// message is moved to the DLQ. This side-effect MUST be documented to the
// operator in the poll surface (C-6, AGENTS.md).
type SQSMessage struct {
	MessageID     string
	Body          string
	ReceiptHandle string
	// Attributes (via MessageAttributeNames=All in ReceiveMessage)
	SentTimestamp          string // epoch ms from ApproximateFirstReceiveTimestamp
	ReceiveCount           string // ApproximateReceiveCount — incremented on EVERY receive
	MessageGroupID         string // FIFO only: from MessageAttributes or system attribute
	MessageDeduplicationID string // FIFO only
}

// SQSQueueAttributes carries selected queue attributes from GetQueueAttributes,
// used to populate the poll form defaults and to detect FIFO queues.
type SQSQueueAttributes struct {
	VisibilityTimeout int // seconds; default for new ReceiveMessage calls
	IsFIFO            bool
}

// SQSPoller is the read interface: receive and queue attribute resolution.
type SQSPoller interface {
	// GetQueueAttributes fetches selected queue attributes. The caller uses
	// the VisibilityTimeout default to pre-fill the poll form (C-6).
	GetQueueAttributes(ctx context.Context, queueURL string) (SQSQueueAttributes, error)
	// ReceiveMessages calls sqs:ReceiveMessage with the given parameters.
	// maxMessages is capped to 10 by the SQS API. visibilitySeconds controls
	// how long each returned message is invisible to other consumers —
	// PEEK leaves this user-chosen (default = queue's configured timeout);
	// messages are NOT deleted here. receiveCount STILL increments, so
	// repeated peeking increments the DLQ-redrive counter.
	ReceiveMessages(ctx context.Context, queueURL string, maxMessages int32, waitSeconds int32, visibilitySeconds int32) ([]SQSMessage, error)
}

// SQSConsumer is the write interface: delete (consume) after display.
type SQSConsumer interface {
	// DeleteMessage permanently removes the message. The receipt handle comes
	// from the preceding ReceiveMessage call and is valid only during the
	// visibility window.
	DeleteMessage(ctx context.Context, queueURL, receiptHandle string) error
}

// SQSSender is the write interface: send a new message to a queue.
type SQSSender interface {
	// SendMessage publishes body to the queue. For FIFO queues, messageGroupID
	// must be non-empty; deduplicationID is optional (empty = content-based
	// dedup if enabled on the queue).
	SendMessage(ctx context.Context, queueURL, body, messageGroupID, deduplicationID string) error
}

// SQSRedriver is the write interface: start a DLQ redrive task.
type SQSRedriver interface {
	// StartMessageMoveTask begins moving messages from the DLQ back to the
	// source queue via StartMessageMoveTask. The sourceARN is the DLQ's ARN
	// (required by the API). Returns the task handle.
	StartMessageMoveTask(ctx context.Context, sourceARN string) (string, error)
}

// SQSClient is the production adapter implementing all four SQS interfaces.
// It wraps *sqs.Client (the generated SDK client) and translates between the
// domain types above and the generated SDK input/output structs.
type SQSClient struct{ SQS *sqs.Client }

var _ SQSPoller = SQSClient{}
var _ SQSConsumer = SQSClient{}
var _ SQSSender = SQSClient{}
var _ SQSRedriver = SQSClient{}

func (c SQSClient) GetQueueAttributes(ctx context.Context, queueURL string) (SQSQueueAttributes, error) {
	out, err := c.SQS.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl: aws.String(queueURL),
		AttributeNames: []sqstypes.QueueAttributeName{
			sqstypes.QueueAttributeNameVisibilityTimeout,
			sqstypes.QueueAttributeNameFifoQueue,
		},
	})
	if err != nil {
		return SQSQueueAttributes{}, err
	}
	attrs := SQSQueueAttributes{}
	if v, ok := out.Attributes[string(sqstypes.QueueAttributeNameVisibilityTimeout)]; ok {
		var n int
		_, _ = parseIntAttr(v, &n)
		attrs.VisibilityTimeout = n
	}
	if v, ok := out.Attributes[string(sqstypes.QueueAttributeNameFifoQueue)]; ok {
		attrs.IsFIFO = v == "true"
	}
	return attrs, nil
}

func (c SQSClient) ReceiveMessages(ctx context.Context, queueURL string, maxMessages int32, waitSeconds int32, visibilitySeconds int32) ([]SQSMessage, error) {
	if maxMessages <= 0 || maxMessages > 10 {
		maxMessages = 10
	}
	out, err := c.SQS.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:              aws.String(queueURL),
		MaxNumberOfMessages:   maxMessages,
		WaitTimeSeconds:       waitSeconds,
		VisibilityTimeout:     visibilitySeconds,
		MessageAttributeNames: []string{"All"},
		AttributeNames: []sqstypes.QueueAttributeName{
			sqstypes.QueueAttributeNameAll,
		},
	})
	if err != nil {
		return nil, err
	}
	msgs := make([]SQSMessage, 0, len(out.Messages))
	for _, m := range out.Messages {
		msg := SQSMessage{
			MessageID:     aws.ToString(m.MessageId),
			Body:          aws.ToString(m.Body),
			ReceiptHandle: aws.ToString(m.ReceiptHandle),
		}
		// System attributes (returned in m.Attributes) carry approximates
		// for sent timestamp and receive count; FIFO identifiers in MessageAttributes.
		if v, ok := m.Attributes[string(sqstypes.MessageSystemAttributeNameApproximateFirstReceiveTimestamp)]; ok {
			msg.SentTimestamp = v
		}
		if v, ok := m.Attributes[string(sqstypes.MessageSystemAttributeNameApproximateReceiveCount)]; ok {
			msg.ReceiveCount = v
		}
		if v, ok := m.Attributes[string(sqstypes.MessageSystemAttributeNameMessageGroupId)]; ok {
			msg.MessageGroupID = v
		}
		if v, ok := m.Attributes[string(sqstypes.MessageSystemAttributeNameMessageDeduplicationId)]; ok {
			msg.MessageDeduplicationID = v
		}
		msgs = append(msgs, msg)
	}
	return msgs, nil
}

func (c SQSClient) DeleteMessage(ctx context.Context, queueURL, receiptHandle string) error {
	_, err := c.SQS.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(queueURL),
		ReceiptHandle: aws.String(receiptHandle),
	})
	return err
}

func (c SQSClient) SendMessage(ctx context.Context, queueURL, body, messageGroupID, deduplicationID string) error {
	in := &sqs.SendMessageInput{
		QueueUrl:    aws.String(queueURL),
		MessageBody: aws.String(body),
	}
	if messageGroupID != "" {
		in.MessageGroupId = aws.String(messageGroupID)
	}
	if deduplicationID != "" {
		in.MessageDeduplicationId = aws.String(deduplicationID)
	}
	_, err := c.SQS.SendMessage(ctx, in)
	return err
}

func (c SQSClient) StartMessageMoveTask(ctx context.Context, sourceARN string) (string, error) {
	out, err := c.SQS.StartMessageMoveTask(ctx, &sqs.StartMessageMoveTaskInput{
		SourceArn: aws.String(sourceARN),
	})
	if err != nil {
		return "", err
	}
	return aws.ToString(out.TaskHandle), nil
}

// parseIntAttr parses a decimal string attribute into n, returning whether
// it succeeded. Used for numeric queue attributes (VisibilityTimeout, etc.).
func parseIntAttr(s string, n *int) (bool, error) {
	if s == "" {
		return false, nil
	}
	var v int
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false, nil
		}
		v = v*10 + int(ch-'0')
	}
	*n = v
	return true, nil
}
