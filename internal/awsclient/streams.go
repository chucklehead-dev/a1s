package awsclient

// Event-stream read seams: CloudWatch Logs FilterLogEvents and CloudTrail
// LookupEvents. Both are window-bounded, token-paged reads consumed by the
// internal/app/streams sources; all aws-sdk-go-v2 usage stays here per the
// layering rules in docs/ARCHITECTURE.md.

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	cttypes "github.com/aws/aws-sdk-go-v2/service/cloudtrail/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
)

// LogEvent is one CloudWatch Logs event row.
type LogEvent struct {
	EventID   string
	Timestamp time.Time
	Stream    string
	Message   string
}

// LogEventsPage is one FilterLogEvents page. A nil NextToken means the
// window has been fully read.
type LogEventsPage struct {
	Events    []LogEvent
	NextToken *string
}

// LogEventsLister reads log events for one log group over a bounded time
// window, continuing from nextToken. pattern is an optional server-side
// CloudWatch filter pattern ("" = no filter).
type LogEventsLister interface {
	FilterLogEvents(ctx context.Context, logGroup string, start, end time.Time, pattern string, nextToken *string, limit int) (LogEventsPage, error)
}

// TrailResource is one resource reference attached to a CloudTrail event.
type TrailResource struct {
	Type string
	Name string
}

// TrailEvent is one CloudTrail management event. RawJSON is the full
// CloudTrailEvent document for the detail peek.
type TrailEvent struct {
	EventID   string
	EventName string
	Username  string
	EventTime time.Time
	Resources []TrailResource
	RawJSON   string
}

// TrailEventsPage is one LookupEvents page. A nil NextToken means the
// window has been fully read.
type TrailEventsPage struct {
	Events    []TrailEvent
	NextToken *string
}

// TrailLookup selects CloudTrail events: a bounded time window, an optional
// ResourceName attribute filter (empty = all management events in window),
// and token-paged continuation.
type TrailLookup struct {
	ResourceName string
	Start, End   time.Time
	NextToken    *string
	Limit        int
}

// TrailEventsLister reads CloudTrail event history. Callers own request
// pacing (LookupEvents is hard-capped at 2 TPS account-wide); see the keyed
// limiter in internal/fetch.
type TrailEventsLister interface {
	LookupEvents(ctx context.Context, q TrailLookup) (TrailEventsPage, error)
}

// CWLLogEventsLister is the production LogEventsLister over a CloudWatch
// Logs client.
type CWLLogEventsLister struct{ Logs *cloudwatchlogs.Client }

func (l CWLLogEventsLister) FilterLogEvents(ctx context.Context, logGroup string, start, end time.Time, pattern string, nextToken *string, limit int) (LogEventsPage, error) {
	input := &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName: &logGroup,
		StartTime:    aws.Int64(start.UnixMilli()),
		EndTime:      aws.Int64(end.UnixMilli()),
		NextToken:    nextToken,
	}
	if pattern != "" {
		input.FilterPattern = &pattern
	}
	if limit > 0 {
		input.Limit = aws.Int32(int32(limit))
	}
	out, err := l.Logs.FilterLogEvents(ctx, input)
	if err != nil {
		return LogEventsPage{}, fmt.Errorf("filter log events for %s: %w", logGroup, err)
	}
	page := LogEventsPage{
		Events:    make([]LogEvent, 0, len(out.Events)),
		NextToken: out.NextToken,
	}
	for _, e := range out.Events {
		page.Events = append(page.Events, LogEvent{
			EventID:   aws.ToString(e.EventId),
			Timestamp: time.UnixMilli(aws.ToInt64(e.Timestamp)).UTC(),
			Stream:    aws.ToString(e.LogStreamName),
			Message:   aws.ToString(e.Message),
		})
	}
	return page, nil
}

// CTTrailEventsLister is the production TrailEventsLister over a CloudTrail
// client, reading the built-in 90-day event history (no trail discovery).
type CTTrailEventsLister struct{ CT *cloudtrail.Client }

func (l CTTrailEventsLister) LookupEvents(ctx context.Context, q TrailLookup) (TrailEventsPage, error) {
	input := &cloudtrail.LookupEventsInput{
		StartTime: aws.Time(q.Start),
		EndTime:   aws.Time(q.End),
		NextToken: q.NextToken,
	}
	if q.Limit > 0 {
		input.MaxResults = aws.Int32(int32(q.Limit))
	}
	if q.ResourceName != "" {
		input.LookupAttributes = []cttypes.LookupAttribute{{
			AttributeKey:   cttypes.LookupAttributeKeyResourceName,
			AttributeValue: &q.ResourceName,
		}}
	}
	out, err := l.CT.LookupEvents(ctx, input)
	if err != nil {
		return TrailEventsPage{}, fmt.Errorf("look up CloudTrail events: %w", err)
	}
	page := TrailEventsPage{
		Events:    make([]TrailEvent, 0, len(out.Events)),
		NextToken: out.NextToken,
	}
	for _, e := range out.Events {
		event := TrailEvent{
			EventID:   aws.ToString(e.EventId),
			EventName: aws.ToString(e.EventName),
			Username:  aws.ToString(e.Username),
			EventTime: aws.ToTime(e.EventTime).UTC(),
			RawJSON:   aws.ToString(e.CloudTrailEvent),
		}
		for _, r := range e.Resources {
			event.Resources = append(event.Resources, TrailResource{
				Type: aws.ToString(r.ResourceType),
				Name: aws.ToString(r.ResourceName),
			})
		}
		page.Events = append(page.Events, event)
	}
	return page, nil
}
