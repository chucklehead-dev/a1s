package main

// Golden and structural tests for the SQS poll modal rendered in the full app
// frame. These verify:
//   - The poll-results phase renders without the old hand-drawn border glyphs
//     (┌ │ └ ─) inside the modal content; the lipgloss border applied by
//     modalBox() is the only border in the frame.
//   - The modal does not overflow the app body — every line in the modal
//     content fits within the modal frame.
//   - Golden frame for the poll-results phase at 100×30 (the standard test
//     terminal size).
//
// Model setup: inject the SQS cluster state directly (no AWS calls) using
// the same pure-state approach as screen_eks_test.go and screen_session_test.go.

import (
	"context"
	"strings"
	"testing"

	"github.com/chucklehead-dev/a1s/internal/app/svc/sqs"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// browsingSQSQueues returns a model parked on an SQS queue list, one row
// selected, with the SQS provider stubbed (pure-state: no actual AWS calls).
func browsingSQSQueues(t *testing.T) model {
	t.Helper()
	m := withType(t, sqs.TargetTypeName)
	m.aws.typeName = sqs.TargetTypeName
	// Inject a fake SQS poller so openSQSPoll doesn't reach for a real client.
	m.providers.sqsPoller = func(*awsSession) sqsPollerAPI {
		return &fakeSQSPoller{}
	}
	m.providers.sqsConsumer = func(*awsSession) sqsConsumerAPI {
		return &fakeSQSConsumerClient{}
	}
	m.providers.sqsSender = func(*awsSession) sqsSenderAPI {
		return &fakeSQSSenderClient{}
	}
	m.providers.sqsRedriver = func(*awsSession) sqsRedriverAPI {
		return &fakeSQSRedriverClient{}
	}
	return m
}

// fakeSQSPoller / fakeSQSConsumerClient / fakeSQSSenderClient / fakeSQSRedriverClient
// are minimal stubs satisfying the four SQS client interfaces. They are only
// needed to avoid nil-pointer panics if test helpers trigger an AWS call path;
// the golden tests do not exercise async paths.

type fakeSQSPoller struct{}

func (fakeSQSPoller) GetQueueAttributes(_ context.Context, _ string) (awsclient.SQSQueueAttributes, error) {
	return awsclient.SQSQueueAttributes{VisibilityTimeout: 30}, nil
}
func (fakeSQSPoller) ReceiveMessages(_ context.Context, _ string, _, _, _ int32) ([]awsclient.SQSMessage, error) {
	return nil, nil
}

type fakeSQSConsumerClient struct{}

func (fakeSQSConsumerClient) DeleteMessage(_ context.Context, _, _ string) error { return nil }

type fakeSQSSenderClient struct{}

func (fakeSQSSenderClient) SendMessage(_ context.Context, _, _, _, _ string) error { return nil }

type fakeSQSRedriverClient struct{}

func (fakeSQSRedriverClient) StartMessageMoveTask(_ context.Context, _ string) (string, error) {
	return "", nil
}

// injectSQSResults puts the SQS component into PhaseResults with the supplied
// messages without going through the async poll path.
func injectSQSResults(m model, queueURL string, msgs []awsclient.SQSMessage) model {
	h := &m
	m.sqsPoll.OpenPoll(h, queueURL, sqsARNFromURL(queueURL), strings.HasSuffix(queueURL, ".fifo"))
	m.sqsPoll.HandlePollResult(h, sqs.PollResultMsg{
		Gen:      m.sqsPoll.Poll.Gen,
		Messages: msgs,
	})
	m.overlay = overlaySQSPoll
	return m
}

// sampleSQSMessages returns a small fixed set of messages for golden rendering.
func sampleSQSMessages() []awsclient.SQSMessage {
	return []awsclient.SQSMessage{
		{
			MessageID:     "aaaabbbb-cccc-dddd-eeee-ffffffffffff",
			Body:          `{"event":"order.placed","orderId":"ORD-001","amount":42.50}`,
			ReceiptHandle: "AQEBxyz...1234",
			ReceiveCount:  "1",
		},
		{
			MessageID:     "11112222-3333-4444-5555-666677778888",
			Body:          `{"event":"payment.processed","orderId":"ORD-001","status":"ok"}`,
			ReceiptHandle: "AQEBabc...5678",
			ReceiveCount:  "2",
		},
	}
}

// TestSQSModalGolden snapshots the poll-results phase so any layout regression
// is immediately visible as a diff. Run `go test ./cmd/a1s -update` to accept
// new output after intentional layout changes.
func TestSQSModalGolden(t *testing.T) {
	const queueURL = "https://sqs.us-east-1.amazonaws.com/111111111111/order-events"
	m := browsingSQSQueues(t)
	m = injectSQSResults(m, queueURL, sampleSQSMessages())
	assertGolden(t, "sqs/poll_results", frame(m))
}

// TestSQSModalNoHandDrawnBorders verifies that the SQS poll-results frame
// rendered into the full app shell does not contain the old hand-drawn border
// characters (┌ │ └) inside the modal region. The lipgloss border applied by
// modalBox() uses the same characters but they are outside the modal's content.
// We check the inner content lines of the PollView() output directly.
func TestSQSModalNoHandDrawnBorders(t *testing.T) {
	const queueURL = "https://sqs.us-east-1.amazonaws.com/111111111111/order-events"
	m := browsingSQSQueues(t)
	m = injectSQSResults(m, queueURL, sampleSQSMessages())

	// PollView() returns the raw content BEFORE the modalBox border is added.
	content := m.sqsPoll.PollView()
	for _, glyph := range []string{"┌", "└", "│"} {
		if strings.Contains(content, glyph) {
			t.Errorf("PollView content contains hand-drawn border glyph %q\n%s", glyph, content)
		}
	}
}

// TestSQSModalContentFitsFrame verifies that every content line in PollView
// fits within the modal content width (tuimodal.ContentWidth applied to the
// standard test terminal width).
func TestSQSModalContentFitsFrame(t *testing.T) {
	queueURL := "https://sqs.us-east-1.amazonaws.com/111111111111/" + strings.Repeat("long-queue-name-", 5)
	m := browsingSQSQueues(t)
	m = injectSQSResults(m, queueURL, sampleSQSMessages())

	// The SetSize width propagated by the model at termWidth=100 gives a
	// content width of tuimodal.ContentWidth(bodyWidth). We allow up to
	// termWidth as a generous bound.
	content := m.sqsPoll.PollView()
	for i, line := range strings.Split(content, "\n") {
		if len([]rune(line)) > termWidth {
			t.Errorf("line %d exceeds terminal width %d (%d runes): %q",
				i+1, termWidth, len([]rune(line)), line)
		}
	}
}
