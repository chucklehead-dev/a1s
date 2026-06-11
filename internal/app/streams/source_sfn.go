package streams

// SFNSource is the streams.Source adapter for Step Functions execution listing.
// It feeds ListExecutions results into the shared event-stream pane machinery.
//
// Design notes:
//   - Like KinesisSource, the time Window is not meaningful for SFN (executions
//     have a StartDate but listing is not time-windowed in the API). The Window
//     parameter is ignored; CanFollow returns true so the pane polls periodically.
//   - Each ListExecutions call returns ALL executions for the state machine
//     (up to the API maximum). The returned cursor is always nil so the pane
//     does not chain pages; follow-by-poll re-arms on the FollowTick path.
//   - RUNNING executions are polled to track status changes. The pane's
//     follow-poll mechanism (FollowTick + FollowDelay backoff) handles re-arm.
//   - Each execution maps to a StreamEvent:
//       ID        = execution ARN
//       Timestamp = StartDate
//       Kind      = KindSFN
//       Actor     = execution name
//       Summary   = "<STATUS>  <name>" truncated to 120 chars
//       Detail    = "start: <time>  status: <status>  arn: <arn>"

import (
	"context"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// SFNSource streams Step Functions executions for a single state machine into
// the shared event-stream pane.
type SFNSource struct {
	Client          awsclient.SFNExecutionLister
	StateMachineARN string
}

func (s *SFNSource) CanFollow() bool { return true }

// Fetch calls ListExecutions and returns all executions as StreamEvents.
// Window and cursor are ignored (SFN listing is not time-windowed).
func (s *SFNSource) Fetch(ctx context.Context, _ Window, _ Cursor) ([]StreamEvent, Cursor, error) {
	executions, err := s.Client.ListExecutions(ctx, s.StateMachineARN)
	if err != nil {
		return nil, nil, err
	}
	events := make([]StreamEvent, 0, len(executions))
	for _, e := range executions {
		events = append(events, sfnExecutionToStream(e))
	}
	// Return nil cursor: pane does not chain pages.
	return events, nil, nil
}

// sfnExecutionToStream maps one SFN execution onto the shared StreamEvent shape.
func sfnExecutionToStream(e awsclient.SFNExecution) StreamEvent {
	summary := string(e.Status) + "  " + e.Name
	const maxSummary = 120
	if len(summary) > maxSummary {
		summary = summary[:maxSummary] + "…"
	}
	detail := "start: " + e.StartDate.Format("2006-01-02T15:04:05Z") +
		"  status: " + string(e.Status) +
		"  arn: " + e.ExecutionARN
	if !e.StopDate.IsZero() {
		detail += "  stop: " + e.StopDate.Format("2006-01-02T15:04:05Z")
	}
	return StreamEvent{
		ID:        e.ExecutionARN,
		Timestamp: e.StartDate,
		Kind:      KindSFN,
		Actor:     e.Name,
		Summary:   summary,
		Detail:    detail,
	}
}
