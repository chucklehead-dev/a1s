package streams

import (
	"context"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
	"github.com/chucklehead-dev/a1s/internal/fetch"
)

// Limiter paces AWS calls per rate key. *fetch.KeyedLimiter implements it;
// tests substitute a recorder.
type Limiter interface {
	Wait(ctx context.Context, key fetch.RateKey) error
}

// TrailSource reads CloudTrail event history through LookupEvents, filtered
// to one resource name (or scope-wide when ResourceName is empty). It is
// poll-only — CanFollow is false because event history delivery lags minutes
// behind the API call — and every Fetch waits on the shared 2 TPS limiter
// bucket for its credential+region before calling AWS.
type TrailSource struct {
	Lister       awsclient.TrailEventsLister
	ResourceName string
	// PageSize bounds one Fetch call; 0 uses the service default.
	PageSize int
	Limiter  Limiter
	RateKey  fetch.RateKey
}

func (s TrailSource) CanFollow() bool { return false }

func (s TrailSource) Fetch(ctx context.Context, window Window, cursor Cursor) ([]StreamEvent, Cursor, error) {
	if s.Limiter != nil {
		if err := s.Limiter.Wait(ctx, s.RateKey); err != nil {
			return nil, nil, err
		}
	}
	page, err := s.Lister.LookupEvents(ctx, awsclient.TrailLookup{
		ResourceName: s.ResourceName,
		Start:        window.Start,
		End:          window.End,
		NextToken:    cursor,
		Limit:        s.PageSize,
	})
	if err != nil {
		return nil, nil, err
	}
	return TrailEventsToStream(page.Events), Cursor(page.NextToken), nil
}

// TrailEventsToStream maps CloudTrail rows onto the shared event shape. The
// typed Resources field rides along so a future row matcher can correlate
// events with loaded resource rows without re-parsing CloudTrailEvent JSON.
func TrailEventsToStream(in []awsclient.TrailEvent) []StreamEvent {
	events := make([]StreamEvent, 0, len(in))
	for _, e := range in {
		event := StreamEvent{
			ID:        e.EventID,
			Timestamp: e.EventTime,
			Kind:      KindTrail,
			Actor:     e.Username,
			Summary:   e.EventName,
			Detail:    e.RawJSON,
		}
		for _, r := range e.Resources {
			event.Resources = append(event.Resources, EventResource{Type: r.Type, Name: r.Name})
		}
		events = append(events, event)
	}
	return events
}
