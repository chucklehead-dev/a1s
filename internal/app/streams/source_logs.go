package streams

import (
	"context"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// LogsSource streams one CloudWatch Logs group through FilterLogEvents.
// Follow mode is a repeated forward poll (with backoff, see NextFollowDelay);
// StartLiveTail was evaluated and deliberately not used — it needs a
// long-lived event stream whose lifecycle doesn't fit the bounded-window
// Fetch contract cleanly.
type LogsSource struct {
	Lister awsclient.LogEventsLister
	Group  string
	// PageSize bounds one Fetch call; 0 uses the service default.
	PageSize int
}

func (s LogsSource) CanFollow() bool { return true }

func (s LogsSource) Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	page, err := s.Lister.FilterLogEvents(ctx, s.Group, window.Start, window.End, cursor, s.PageSize)
	if err != nil {
		return nil, nil, err
	}
	events := make([]StreamEvent, 0, len(page.Events))
	for _, e := range page.Events {
		events = append(events, StreamEvent{
			ID:        logEventKey(e),
			Timestamp: e.Timestamp,
			Kind:      KindLogs,
			Summary:   SummaryHead(e.Message),
			Detail:    e.Message,
		})
	}
	return events, Cursor(page.NextToken), nil
}

// logEventKey derives a stable per-event dedupe key: FilterLogEvents event
// ids are opaque and unique; fall back to stream+timestamp+message head if
// the API ever omits one.
func logEventKey(e awsclient.LogEvent) string {
	if e.EventID != "" {
		return e.EventID
	}
	return e.Stream + "/" + e.Timestamp.UTC().Format("20060102T150405.000") + "/" + SummaryHead(e.Message)
}
