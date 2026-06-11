package streams

// KinesisSource is the streams.Source adapter for Kinesis shard tailing.
// It multiplexes multiple shards into the shared event-stream pane machinery.
//
// C-7 REPORTED seam finding: the Source interface's time-Window-based fetch
// contract does not match Kinesis's iterator-based positioning. The Source
// cursor (Cursor = *string) is used to carry per-shard next iterator state as
// a JSON-encoded map, and the Window parameter is ignored. This adapts the
// interface without modification. The source is stateful: it stores iterators
// in the Cursor, so each FollowTick poll passes the cursor from the previous
// call. The pane's HandleFollowTick always passes nil cursor (it uses the
// forward-window pattern), so KinesisSource overrides the cursor by storing
// its own iterator state internally (via a pointer to a shared cursor slot
// updated on each Fetch). This is the cleanest fit given the interface shape;
// a purpose-built Kinesis surface would own the polling loop directly, but
// the stream pane's follow-by-poll machinery works correctly once the source
// can carry its state between calls.
//
// Implementation detail: KinesisSource is a *pointer receiver* type so the
// internal iterator state (nextIters) persists across Fetch calls. The pane
// stores it as a Source interface; since it was constructed as *KinesisSource,
// the same pointer is called on every subsequent Fetch/FollowTick.

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// KinesisSource streams Kinesis records from one or more shards of a single
// stream into the shared event-stream pane, using GetRecords polling.
// It must be used as a pointer (*KinesisSource) so iterator state persists.
type KinesisSource struct {
	Client     awsclient.KinesisClient
	StreamName string
	// Shards is the ordered list of shard IDs to tail.
	Shards []string
	// IteratorType is the starting position for each shard (resolved once,
	// on the first Fetch call). LATEST is the default.
	IteratorType awsclient.KinesisIteratorType
	// AfterSequence is the starting sequence number for
	// AT/AFTER_SEQUENCE_NUMBER iterator types.
	AfterSequence string
	// AtTimestamp is the starting timestamp for AT_TIMESTAMP iterator type.
	AtTimestamp time.Time
	// RecordsPerShard bounds one GetRecords call per shard per Fetch; 0 = 100.
	RecordsPerShard int

	// nextIters holds the per-shard next iterator after each poll. nil means
	// the iterators have not been seeded yet (first Fetch call).
	nextIters map[string]string
}

func (s *KinesisSource) CanFollow() bool { return true }

// Fetch polls all shards once. On the first call (nextIters == nil) it seeds
// shard iterators via GetShardIterator. On subsequent calls it uses the stored
// per-shard iterators. Window is ignored (Kinesis is iterator-based, not
// time-window-based). The returned cursor is always nil so the pane does not
// chain continuous pages; follow-by-poll re-arms on the FollowTick path.
func (s *KinesisSource) Fetch(ctx context.Context, _ Window, _ Cursor) ([]StreamEvent, Cursor, error) {
	if s.nextIters == nil {
		// First Fetch: seed shard iterators from the configured IteratorType.
		iters := make(map[string]string, len(s.Shards))
		for _, shardID := range s.Shards {
			it, err := s.Client.GetShardIterator(ctx, s.StreamName, shardID, s.IteratorType, s.AfterSequence, s.AtTimestamp)
			if err != nil {
				return nil, nil, err
			}
			iters[shardID] = it
		}
		s.nextIters = iters
	}

	limit := s.RecordsPerShard
	if limit <= 0 {
		limit = 100
	}

	var events []StreamEvent
	next := make(map[string]string, len(s.nextIters))
	for shardID, iterator := range s.nextIters {
		if iterator == "" {
			// Shard at SHARD_END; no new records.
			next[shardID] = ""
			continue
		}
		page, err := s.Client.GetRecords(ctx, iterator, limit)
		if err != nil {
			// Per-shard throttle or expired iterator — propagate; the pane
			// backs off and surfaces a status note via the error path.
			return nil, nil, err
		}
		for _, r := range page.Records {
			events = append(events, kinesisRecordToStream(s.StreamName, shardID, r))
		}
		next[shardID] = page.NextShardIterator
	}
	s.nextIters = next

	sort.SliceStable(events, func(i, j int) bool {
		return events[i].Timestamp.Before(events[j].Timestamp)
	})

	// Return nil cursor so the pane does not chain. The follow-poll loop
	// re-arms via FollowTick after FollowDelay.
	return events, nil, nil
}

// kinesisRecordToStream maps one Kinesis record onto the shared StreamEvent
// shape: Timestamp = ApproximateArrivalTimestamp, Actor = PartitionKey,
// Summary = body head (first 120 chars), Detail = full body string.
func kinesisRecordToStream(streamName, shardID string, r awsclient.KinesisRecord) StreamEvent {
	body := string(r.Data)
	summary := body
	const maxSummary = 120
	if len(summary) > maxSummary {
		if i := strings.IndexByte(summary, '\n'); i >= 0 && i < maxSummary {
			summary = summary[:i]
		} else {
			summary = summary[:maxSummary] + "…"
		}
	}
	id := streamName + "/" + shardID + "/" + r.SequenceNumber
	return StreamEvent{
		ID:        id,
		Timestamp: r.ApproximateArrivalTimestamp,
		Kind:      KindKinesis,
		Actor:     r.PartitionKey,
		Summary:   summary,
		Detail:    body,
	}
}
