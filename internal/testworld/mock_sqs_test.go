package testworld

// Smithy-fidelity round-trips for SQS operations: the REAL generated sqs.Client
// drives the mock, so the generated awsAwsjson10 (de)serializers prove the wire
// shapes (X-Amz-Target header, JSON body, JSON response) match the smithy model.
//
// Operations covered: GetQueueAttributes, ReceiveMessage, DeleteMessage,
// SendMessage, StartMessageMoveTask.
//
// NOT modeled (live-tier-only per the design):
//   - Visibility-timeout reappearance after the timeout elapses.
//   - StartMessageMoveTask progress / completion (returns task handle only).
//   - FIFO dedup enforcement (dedup IDs are stored and returned, not enforced).

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
)

const (
	testQueueURL = "https://sqs.us-east-1.amazonaws.com/123456789012/test-queue"
	testQueueARN = "arn:aws:sqs:us-east-1:123456789012:test-queue"
	testDLQURL   = "https://sqs.us-east-1.amazonaws.com/123456789012/test-dlq"
	testDLQARN   = "arn:aws:sqs:us-east-1:123456789012:test-dlq"
	fifoQueueURL = "https://sqs.us-east-1.amazonaws.com/123456789012/test-queue.fifo"
)

// sqsWorld builds a list-basic world extended with SQS queue fixtures.
func sqsWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 42, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.SQSQueues = []SQSQueueFixture{
		{
			Region:            region,
			QueueURL:          testQueueURL,
			QueueARN:          testQueueARN,
			IsFIFO:            false,
			VisibilityTimeout: 30,
			Messages: []SQSMessageFixture{
				{MessageID: "msg-1", Body: `{"order":"pizza"}`, SentTimestamp: 1700000001000},
				{MessageID: "msg-2", Body: `{"order":"pasta"}`, SentTimestamp: 1700000002000},
				{MessageID: "msg-3", Body: `{"order":"salad"}`, SentTimestamp: 1700000003000},
			},
		},
		{
			Region:            region,
			QueueURL:          testDLQURL,
			QueueARN:          testDLQARN,
			IsFIFO:            false,
			VisibilityTimeout: 60,
			Messages: []SQSMessageFixture{
				{MessageID: "dlq-msg-1", Body: `{"failed":"true"}`, SentTimestamp: 1700000010000},
			},
		},
		{
			Region:            region,
			QueueURL:          fifoQueueURL,
			IsFIFO:            true,
			VisibilityTimeout: 30,
			Messages: []SQSMessageFixture{
				{MessageID: "fifo-msg-1", Body: `{"fifo":"yes"}`, MessageGroupID: "group-A", MessageDeduplicationID: "dedup-1"},
			},
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "sqs")
	return world
}

func sqsTestClient(t *testing.T, world World) *sqs.Client {
	t.Helper()
	server := httptest.NewServer(NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl")))
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	return sqs.New(sqs.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
}

// ─── GetQueueAttributes ──────────────────────────────────────────────────────

func TestSQSMockGetQueueAttributes(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       aws.String(testQueueURL),
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("GetQueueAttributes: %v", err)
	}
	if out.Attributes["VisibilityTimeout"] != "30" {
		t.Errorf("VisibilityTimeout = %q, want '30'", out.Attributes["VisibilityTimeout"])
	}
	if out.Attributes["FifoQueue"] != "false" {
		t.Errorf("FifoQueue = %q, want 'false'", out.Attributes["FifoQueue"])
	}
}

func TestSQSMockGetQueueAttributesFIFO(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       aws.String(fifoQueueURL),
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("GetQueueAttributes FIFO: %v", err)
	}
	if out.Attributes["FifoQueue"] != "true" {
		t.Errorf("FifoQueue = %q, want 'true' for FIFO queue", out.Attributes["FifoQueue"])
	}
}

func TestSQSMockGetQueueAttributesUnknownQueue(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	_, err := client.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       aws.String("https://sqs.us-east-1.amazonaws.com/123/no-such-queue"),
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "AWS.SimpleQueueService.NonExistentQueue" {
		t.Fatalf("unknown queue error = %v, want NonExistentQueue", err)
	}
}

// ─── ReceiveMessage ───────────────────────────────────────────────────────────

func TestSQSMockReceiveMessage(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	out, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 2,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("ReceiveMessage: %v", err)
	}
	if len(out.Messages) != 2 {
		t.Fatalf("ReceiveMessage: got %d messages, want 2", len(out.Messages))
	}
	if aws.ToString(out.Messages[0].MessageId) != "msg-1" {
		t.Errorf("first message ID = %q, want 'msg-1'", aws.ToString(out.Messages[0].MessageId))
	}
	if aws.ToString(out.Messages[0].Body) != `{"order":"pizza"}` {
		t.Errorf("first message body = %q", aws.ToString(out.Messages[0].Body))
	}
	if out.Messages[0].ReceiptHandle == nil || *out.Messages[0].ReceiptHandle == "" {
		t.Error("ReceiptHandle should be set")
	}
}

// TestSQSMockReceiveMessageIncrementsReceiveCount verifies the DLQ side-effect:
// each ReceiveMessage call increments ApproximateReceiveCount.
func TestSQSMockReceiveMessageIncrementsReceiveCount(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	// First receive.
	out1, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 1,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("first ReceiveMessage: %v", err)
	}
	if len(out1.Messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(out1.Messages))
	}
	rc1 := out1.Messages[0].Attributes["ApproximateReceiveCount"]
	if rc1 != "1" {
		t.Errorf("ApproximateReceiveCount after first receive = %q, want '1'", rc1)
	}

	// Second receive (same message — simulates peeking again).
	out2, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 1,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("second ReceiveMessage: %v", err)
	}
	if len(out2.Messages) < 1 {
		t.Fatal("second receive returned no messages")
	}
	rc2 := out2.Messages[0].Attributes["ApproximateReceiveCount"]
	if rc2 != "2" {
		t.Errorf("ApproximateReceiveCount after second receive = %q, want '2' (DLQ counter increments on every peek)", rc2)
	}
}

func TestSQSMockReceiveMessageMaxMessages(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	// Request more than the seeded 3 messages.
	out, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 10,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("ReceiveMessage: %v", err)
	}
	if len(out.Messages) != 3 {
		t.Errorf("got %d messages, want 3 (capped by seeded count)", len(out.Messages))
	}
}

// ─── DeleteMessage ────────────────────────────────────────────────────────────

func TestSQSMockDeleteMessageAndConsume(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	// Receive the first message to get its receipt handle.
	recv, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 1,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil || len(recv.Messages) == 0 {
		t.Fatalf("receive before delete: %v / %d msgs", err, len(recv.Messages))
	}
	rh := recv.Messages[0].ReceiptHandle

	// Delete (consume) the message.
	_, err = client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(testQueueURL),
		ReceiptHandle: rh,
	})
	if err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}

	// Receive again: the deleted message should not appear.
	recv2, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 10,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("receive after delete: %v", err)
	}
	for _, m := range recv2.Messages {
		if aws.ToString(m.MessageId) == "msg-1" {
			t.Error("deleted message msg-1 should not appear in subsequent receives")
		}
	}
}

// ─── SendMessage ─────────────────────────────────────────────────────────────

func TestSQSMockSendMessage(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	out, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(testQueueURL),
		MessageBody: aws.String(`{"new":"message"}`),
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if aws.ToString(out.MessageId) == "" {
		t.Error("SendMessage should return a MessageId")
	}
}

func TestSQSMockSendMessageFIFO(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	out, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:               aws.String(fifoQueueURL),
		MessageBody:            aws.String(`{"fifo":"message"}`),
		MessageGroupId:         aws.String("group-1"),
		MessageDeduplicationId: aws.String("dedup-42"),
	})
	if err != nil {
		t.Fatalf("SendMessage FIFO: %v", err)
	}
	if aws.ToString(out.MessageId) == "" {
		t.Error("FIFO SendMessage should return a MessageId")
	}
}

func TestSQSMockSendMessageEmptyBodyFails(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	_, err := client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(testQueueURL),
		MessageBody: aws.String(""),
	})
	if err == nil {
		t.Error("SendMessage with empty body should fail")
	}
}

// ─── StartMessageMoveTask ─────────────────────────────────────────────────────

func TestSQSMockStartMessageMoveTask(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	out, err := client.StartMessageMoveTask(ctx, &sqs.StartMessageMoveTaskInput{
		SourceArn: aws.String(testDLQARN),
	})
	if err != nil {
		t.Fatalf("StartMessageMoveTask: %v", err)
	}
	if aws.ToString(out.TaskHandle) == "" {
		t.Error("StartMessageMoveTask should return a TaskHandle")
	}
	// TaskHandle is deterministic.
	out2, err := client.StartMessageMoveTask(ctx, &sqs.StartMessageMoveTaskInput{
		SourceArn: aws.String(testDLQARN),
	})
	if err != nil {
		t.Fatalf("second StartMessageMoveTask: %v", err)
	}
	if aws.ToString(out.TaskHandle) != aws.ToString(out2.TaskHandle) {
		t.Error("TaskHandle should be deterministic for the same SourceArn")
	}
}

func TestSQSMockStartMessageMoveTaskMissingArn(t *testing.T) {
	world := sqsWorld(t)
	client := sqsTestClient(t, world)
	ctx := context.Background()

	_, err := client.StartMessageMoveTask(ctx, &sqs.StartMessageMoveTaskInput{
		SourceArn: aws.String(""),
	})
	if err == nil {
		t.Error("StartMessageMoveTask with empty SourceArn should fail")
	}
}

// ─── MockError shaping ────────────────────────────────────────────────────────

func TestSQSMockErrorReceiveMessage(t *testing.T) {
	world := sqsWorld(t)
	world.Errors = append(world.Errors, MockError{
		Service:   "sqs",
		Operation: "ReceiveMessage",
		Code:      "AWS.SimpleQueueService.AccessDenied",
		Message:   "Access denied by test",
		Status:    403,
		Times:     1, // transient
	})
	client := sqsTestClient(t, world)
	ctx := context.Background()

	// First call: transient error.
	_, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 1,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err == nil {
		t.Error("first ReceiveMessage should fail with injected error")
	}

	// Second call: error consumed, should succeed.
	out, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(testQueueURL),
		MaxNumberOfMessages: 1,
		AttributeNames:      []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameAll},
	})
	if err != nil {
		t.Fatalf("second ReceiveMessage after transient error should succeed: %v", err)
	}
	if len(out.Messages) == 0 {
		t.Error("second receive should return messages")
	}
}

// ─── Oracle assertions ────────────────────────────────────────────────────────

// TestSQSSQSOracleMessageIDs verifies the seeded world has the expected message IDs
// so integration tests can assert against a known oracle.
func TestSQSSQSOracleMessageIDs(t *testing.T) {
	world := sqsWorld(t)
	if len(world.SQSQueues) != 3 {
		t.Fatalf("want 3 queues, got %d", len(world.SQSQueues))
	}
	q := world.SQSQueues[0]
	if q.QueueURL != testQueueURL {
		t.Errorf("first queue URL = %q, want %q", q.QueueURL, testQueueURL)
	}
	ids := make([]string, len(q.Messages))
	for i, m := range q.Messages {
		ids[i] = m.MessageID
	}
	want := []string{"msg-1", "msg-2", "msg-3"}
	for i, w := range want {
		if i >= len(ids) || ids[i] != w {
			t.Errorf("message[%d] ID = %q, want %q", i, ids[i], w)
		}
	}
}
