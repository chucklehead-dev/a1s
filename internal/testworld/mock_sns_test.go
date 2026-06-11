package testworld

// Smithy-fidelity round-trips for SNS operations: the REAL generated sns.Client
// drives the mock, so the generated awsAwsquery (de)serializers prove the wire
// shapes (form-encoded POST body + XML response) match the smithy model.
//
// Operations covered: Publish, GetTopicAttributes.
//
// NOT modeled:
//   - Deduplication enforcement for FIFO topics (IDs are stored/returned, not enforced).
//   - Message attribute binary values.
//   - SMS/mobile push targets (topic-only publish is the surface).

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/smithy-go"
)

const (
	testTopicARN     = "arn:aws:sns:us-east-1:123456789012:test-topic"
	testFIFOTopicARN = "arn:aws:sns:us-east-1:123456789012:test-topic.fifo"
)

// snsWorld builds a list-basic world extended with SNS topic fixtures.
func snsWorld(t *testing.T) World {
	t.Helper()
	world, err := Generate(GenerateOptions{Seed: 42, Profile: ProfileListBasic, CorpusDir: writeMiniCorpus(t)})
	if err != nil {
		t.Fatal(err)
	}
	region := world.Regions[0]
	world.SNSTopics = []SNSTopicFixture{
		{
			Region:                 region,
			TopicARN:               testTopicARN,
			DisplayName:            "Test Topic",
			SubscriptionsConfirmed: 3,
		},
		{
			Region:                 region,
			TopicARN:               testFIFOTopicARN,
			DisplayName:            "Test FIFO Topic",
			SubscriptionsConfirmed: 1,
		},
	}
	world.AWSMock.AllowedServices = append(world.AWSMock.AllowedServices, "sns")
	return world
}

func snsTestClient(t *testing.T, world World) (*sns.Client, *MockServer) {
	t.Helper()
	handler := NewMockHandler(world, filepath.Join(t.TempDir(), "calls.jsonl"))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	creds := credentials.NewStaticCredentialsProvider("key", "secret", "token")
	client := sns.New(sns.Options{
		Region:       world.Regions[0],
		Credentials:  creds,
		BaseEndpoint: aws.String(server.URL),
	})
	return client, handler.(*MockServer)
}

// ─── GetTopicAttributes ──────────────────────────────────────────────────────

func TestSNSMockGetTopicAttributes(t *testing.T) {
	world := snsWorld(t)
	client, _ := snsTestClient(t, world)
	ctx := context.Background()

	out, err := client.GetTopicAttributes(ctx, &sns.GetTopicAttributesInput{
		TopicArn: aws.String(testTopicARN),
	})
	if err != nil {
		t.Fatalf("GetTopicAttributes: %v", err)
	}
	if out.Attributes["DisplayName"] != "Test Topic" {
		t.Errorf("DisplayName = %q, want %q", out.Attributes["DisplayName"], "Test Topic")
	}
	if out.Attributes["SubscriptionsConfirmed"] != "3" {
		t.Errorf("SubscriptionsConfirmed = %q, want '3'", out.Attributes["SubscriptionsConfirmed"])
	}
	if out.Attributes["TopicArn"] != testTopicARN {
		t.Errorf("TopicArn = %q, want %q", out.Attributes["TopicArn"], testTopicARN)
	}
}

func TestSNSMockGetTopicAttributesNotFound(t *testing.T) {
	world := snsWorld(t)
	client, _ := snsTestClient(t, world)
	ctx := context.Background()

	_, err := client.GetTopicAttributes(ctx, &sns.GetTopicAttributesInput{
		TopicArn: aws.String("arn:aws:sns:us-east-1:123456789012:no-such-topic"),
	})
	if err == nil {
		t.Fatal("expected error for unknown topic, got nil")
	}
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected smithy.APIError, got %T: %v", err, err)
	}
	if apiErr.ErrorCode() != "NotFound" {
		t.Errorf("error code = %q, want 'NotFound'", apiErr.ErrorCode())
	}
}

// ─── Publish ─────────────────────────────────────────────────────────────────

func TestSNSMockPublish(t *testing.T) {
	world := snsWorld(t)
	client, mock := snsTestClient(t, world)
	ctx := context.Background()

	const body = `{"event":"test-publish"}`
	out, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: aws.String(testTopicARN),
		Message:  aws.String(body),
		Subject:  aws.String("test subject"),
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if out.MessageId == nil || *out.MessageId == "" {
		t.Fatal("Publish: empty MessageId in response")
	}
	if !strings.HasPrefix(*out.MessageId, "mock-msg-") {
		t.Errorf("MessageId = %q, want prefix 'mock-msg-'", *out.MessageId)
	}

	// Verify the published message was tracked in mutable state.
	mock.mu.Lock()
	published := mock.snsPublishedMessages[testTopicARN]
	mock.mu.Unlock()

	if len(published) != 1 {
		t.Fatalf("tracked published count = %d, want 1", len(published))
	}
	if published[0].Message != body {
		t.Errorf("tracked Message = %q, want %q", published[0].Message, body)
	}
	if published[0].Subject != "test subject" {
		t.Errorf("tracked Subject = %q, want 'test subject'", published[0].Subject)
	}
	if published[0].MessageID != *out.MessageId {
		t.Errorf("tracked MessageId = %q, want %q", published[0].MessageID, *out.MessageId)
	}
}

func TestSNSMockPublishFIFORequiresGroupID(t *testing.T) {
	world := snsWorld(t)
	client, _ := snsTestClient(t, world)
	ctx := context.Background()

	// Publish to a FIFO topic without a MessageGroupId — must fail.
	_, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: aws.String(testFIFOTopicARN),
		Message:  aws.String("missing group id"),
	})
	if err == nil {
		t.Fatal("expected error for FIFO publish without MessageGroupId, got nil")
	}
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected smithy.APIError, got %T: %v", err, err)
	}
	if apiErr.ErrorCode() != "InvalidParameter" {
		t.Errorf("error code = %q, want 'InvalidParameter'", apiErr.ErrorCode())
	}
}

func TestSNSMockPublishFIFOWithGroupID(t *testing.T) {
	world := snsWorld(t)
	client, mock := snsTestClient(t, world)
	ctx := context.Background()

	out, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn:               aws.String(testFIFOTopicARN),
		Message:                aws.String("fifo message"),
		MessageGroupId:         aws.String("group-A"),
		MessageDeduplicationId: aws.String("dedup-1"),
	})
	if err != nil {
		t.Fatalf("Publish FIFO: %v", err)
	}
	if out.MessageId == nil || *out.MessageId == "" {
		t.Fatal("Publish FIFO: empty MessageId")
	}

	// Verify mutable state tracks FIFO-specific fields.
	mock.mu.Lock()
	published := mock.snsPublishedMessages[testFIFOTopicARN]
	mock.mu.Unlock()

	if len(published) != 1 {
		t.Fatalf("tracked FIFO published count = %d, want 1", len(published))
	}
	if published[0].MessageGroupID != "group-A" {
		t.Errorf("tracked MessageGroupId = %q, want 'group-A'", published[0].MessageGroupID)
	}
	if published[0].DeduplicationID != "dedup-1" {
		t.Errorf("tracked DeduplicationId = %q, want 'dedup-1'", published[0].DeduplicationID)
	}
}

func TestSNSMockPublishTopicNotFound(t *testing.T) {
	world := snsWorld(t)
	client, _ := snsTestClient(t, world)
	ctx := context.Background()

	_, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: aws.String("arn:aws:sns:us-east-1:123456789012:no-such-topic"),
		Message:  aws.String("hello"),
	})
	if err == nil {
		t.Fatal("expected error for unknown topic, got nil")
	}
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected smithy.APIError, got %T: %v", err, err)
	}
	if apiErr.ErrorCode() != "NotFound" {
		t.Errorf("error code = %q, want 'NotFound'", apiErr.ErrorCode())
	}
}

func TestSNSMockPublishMockError(t *testing.T) {
	world := snsWorld(t)
	world.Errors = append(world.Errors, MockError{
		Service:   "sns",
		Operation: "Publish",
		Code:      "AuthorizationError",
		Message:   "not authorized",
		Status:    403,
	})
	client, _ := snsTestClient(t, world)
	ctx := context.Background()

	_, err := client.Publish(ctx, &sns.PublishInput{
		TopicArn: aws.String(testTopicARN),
		Message:  aws.String("should fail"),
	})
	if err == nil {
		t.Fatal("expected mock error, got nil")
	}
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected smithy.APIError, got %T: %v", err, err)
	}
	if apiErr.ErrorCode() != "AuthorizationError" {
		t.Errorf("error code = %q, want 'AuthorizationError'", apiErr.ErrorCode())
	}
}
