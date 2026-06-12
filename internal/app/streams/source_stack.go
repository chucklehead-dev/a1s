package streams

// StackEventsSource is the streams.Source adapter for CloudFormation stack
// events: enter on an AWS::CloudFormation::Stack row drills into the stack's
// DescribeStackEvents history through the shared event-stream pane.
//
// Design notes:
//   - Poll-only, like the trail source: stack events land after the fact and
//     CanFollow is false (refresh / window keys re-read).
//   - DescribeStackEvents carries NO time-window parameters — it is
//     newest-first and token-paged only — so the pane Window applies
//     client-side: events newer than the window end are skipped, and the
//     cursor chain stops as soon as a page reaches events older than the
//     window start (everything after it is older still).
//   - Each event maps to a StreamEvent:
//       ID        = EventId
//       Timestamp = Timestamp
//       Kind      = KindStack
//       Actor     = LogicalResourceId  (the "Logical ID" pane column)
//       Summary   = ResourceStatus     (the "Status" pane column)
//       Detail    = a JSON document carrying the full event (logical id,
//                   resource type, status, and the status REASON) so the
//                   peek renders it through the YAML machinery.

import (
	"context"
	"encoding/json"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// StackEventsSource streams one stack's CloudFormation event history into
// the shared event-stream pane.
type StackEventsSource struct {
	Lister    awsclient.StackEventsLister
	StackName string
}

func (s StackEventsSource) CanFollow() bool { return false }

// Fetch reads one DescribeStackEvents page and windows it client-side.
func (s StackEventsSource) Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	page, err := s.Lister.DescribeStackEvents(ctx, s.StackName, cursor)
	if err != nil {
		return nil, nil, err
	}
	events := make([]StreamEvent, 0, len(page.Events))
	exhausted := false
	for _, e := range page.Events {
		if e.Timestamp.Before(window.Start) {
			// Newest-first: every later row (and every later page) is older
			// than the window; stop chaining.
			exhausted = true
			break
		}
		if e.Timestamp.After(window.End) {
			continue
		}
		events = append(events, stackEventToStream(e))
	}
	if exhausted {
		return events, nil, nil
	}
	return events, Cursor(page.NextToken), nil
}

// stackEventToStream maps one stack event onto the shared StreamEvent shape.
func stackEventToStream(e awsclient.StackEvent) StreamEvent {
	return StreamEvent{
		ID:        e.EventID,
		Timestamp: e.Timestamp,
		Kind:      KindStack,
		Actor:     e.LogicalResourceID,
		Summary:   e.ResourceStatus,
		Detail:    stackEventDetailJSON(e),
	}
}

// stackEventDetailJSON renders the full event as a JSON document for the
// peek (which pretty-prints valid JSON through the YAML machinery). The
// status REASON lives here — it is too long for a table cell but is the
// field operators peek for.
func stackEventDetailJSON(e awsclient.StackEvent) string {
	doc := map[string]string{
		"eventId":           e.EventID,
		"stackName":         e.StackName,
		"logicalResourceId": e.LogicalResourceID,
		"resourceType":      e.ResourceType,
		"resourceStatus":    e.ResourceStatus,
		"timestamp":         e.Timestamp.Format("2006-01-02T15:04:05Z"),
	}
	if e.StatusReason != "" {
		doc["resourceStatusReason"] = e.StatusReason
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return e.ResourceStatus
	}
	return string(raw)
}
