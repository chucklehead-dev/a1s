package streams

import (
	"context"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// Filterable is the optional Source extension for server-side filtering:
// WithPattern derives a source whose reads apply the pattern server-side
// (CloudWatch filter-pattern syntax for logs).
type Filterable interface {
	WithPattern(pattern string) Source
}

// TailOpener is the optional Source extension for server-push live tailing.
// CanTail reports whether a tail transport is actually wired; OpenTail dials
// the stream. Sources without it (or with CanTail false) follow by repeated
// forward polls instead.
type TailOpener interface {
	CanTail() bool
	OpenTail(ctx context.Context) (awsclient.LiveTailSession, error)
}

// LogsSource streams one CloudWatch Logs group. Bounded reads go through
// FilterLogEvents (with the optional server-side Pattern); follow mode
// prefers a StartLiveTail session when Tailer is wired and falls back to
// repeated forward polls with backoff (see NextFollowDelay) when it is not
// or when the tail stream fails — the documented fallback (and the SDK-mock
// test path: the mock does not model the streaming protocol).
type LogsSource struct {
	Lister awsclient.LogEventsLister
	// Tailer enables live tail; nil falls back to polling follow.
	Tailer awsclient.LiveTailStarter
	Group  string
	// Pattern is the server-side CloudWatch filter pattern ("" = no filter).
	Pattern string
	// PageSize bounds one Fetch call; 0 uses the service default.
	PageSize int
}

func (s LogsSource) CanFollow() bool { return true }

func (s LogsSource) WithPattern(pattern string) Source {
	s.Pattern = pattern
	return s
}

func (s LogsSource) CanTail() bool { return s.Tailer != nil }

func (s LogsSource) OpenTail(ctx context.Context) (awsclient.LiveTailSession, error) {
	return s.Tailer.StartLiveTail(ctx, s.Group, s.Pattern)
}

func (s LogsSource) Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	page, err := s.Lister.FilterLogEvents(ctx, s.Group, window.Start, window.End, s.Pattern, cursor, s.PageSize)
	if err != nil {
		return nil, nil, err
	}
	return LogEventsToStream(page.Events), Cursor(page.NextToken), nil
}

// LogEventsToStream maps CloudWatch rows onto the shared event shape; it is
// shared by the bounded Fetch path and the live tail drain.
func LogEventsToStream(in []awsclient.LogEvent) []StreamEvent {
	events := make([]StreamEvent, 0, len(in))
	for _, e := range in {
		events = append(events, StreamEvent{
			ID:        logEventKey(e),
			Timestamp: e.Timestamp,
			Kind:      KindLogs,
			Summary:   SummaryHead(e.Message),
			Detail:    e.Message,
		})
	}
	return events
}

// logEventKey derives a stable per-event dedupe key: FilterLogEvents event
// ids are opaque and unique; live tail events carry none, so they fall back
// to stream+timestamp+message head.
func logEventKey(e awsclient.LogEvent) string {
	if e.EventID != "" {
		return e.EventID
	}
	return e.Stream + "/" + e.Timestamp.UTC().Format("20060102T150405.000") + "/" + SummaryHead(e.Message)
}
