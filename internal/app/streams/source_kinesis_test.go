package streams_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// --- stub Kinesis client ---

type kinesisStub struct {
	itersFn func(shardID string) string
	recsFn  func(iterator string) (awsclient.KinesisRecordsPage, error)
	putErr  error
}

func (s *kinesisStub) ListShards(_ context.Context, _ string) ([]awsclient.KinesisShard, error) {
	return nil, nil
}

func (s *kinesisStub) GetShardIterator(_ context.Context, _, shardID string, _ awsclient.KinesisIteratorType, _ string, _ time.Time) (string, error) {
	if s.itersFn != nil {
		return s.itersFn(shardID), nil
	}
	return "it-" + shardID, nil
}

func (s *kinesisStub) GetRecords(_ context.Context, iterator string, _ int) (awsclient.KinesisRecordsPage, error) {
	if s.recsFn != nil {
		return s.recsFn(iterator)
	}
	return awsclient.KinesisRecordsPage{NextShardIterator: "next-" + iterator}, nil
}

func (s *kinesisStub) PutRecord(_ context.Context, _, _ string, _ []byte) error {
	return s.putErr
}

func TestKinesisSourceFetchSeeds(t *testing.T) {
	seededIterators := map[string]string{
		"shard-0": "it-0",
		"shard-1": "it-1",
	}
	pages := map[string]awsclient.KinesisRecordsPage{
		"it-0": {Records: []awsclient.KinesisRecord{{SequenceNumber: "seq-0-0", PartitionKey: "pk-0", Data: []byte("record-0"), ApproximateArrivalTimestamp: time.Now()}}, NextShardIterator: "it-0-next"},
		"it-1": {Records: []awsclient.KinesisRecord{{SequenceNumber: "seq-1-0", PartitionKey: "pk-1", Data: []byte("record-1"), ApproximateArrivalTimestamp: time.Now()}}, NextShardIterator: "it-1-next"},
	}
	stub := &kinesisStub{
		itersFn: func(shardID string) string { return seededIterators[shardID] },
		recsFn:  func(it string) (awsclient.KinesisRecordsPage, error) { return pages[it], nil },
	}
	src := &streams.KinesisSource{
		Client:       stub,
		StreamName:   "my-stream",
		Shards:       []string{"shard-0", "shard-1"},
		IteratorType: awsclient.KinesisIteratorTypeLatest,
	}

	// First Fetch: seeds iterators and polls records.
	evts, cur, err := src.Fetch(context.Background(), streams.Window{}, nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(evts) != 2 {
		t.Fatalf("got %d events, want 2 (one per shard)", len(evts))
	}
	// Cursor is nil (Kinesis source always returns nil cursor).
	if cur != nil {
		t.Errorf("cursor = non-nil, want nil (Kinesis returns nil cursor)")
	}
	// Events carry the partition key as Actor.
	for _, e := range evts {
		if e.Kind != streams.KindKinesis {
			t.Errorf("event.Kind = %v, want KindKinesis", e.Kind)
		}
		if e.Actor == "" {
			t.Error("event.Actor (PartitionKey) is empty")
		}
		if e.ID == "" {
			t.Error("event.ID is empty")
		}
	}
}

func TestKinesisSourceFetchAdvancesIterators(t *testing.T) {
	callCount := 0
	stub := &kinesisStub{
		itersFn: func(shardID string) string { return "it-" + shardID },
		recsFn: func(it string) (awsclient.KinesisRecordsPage, error) {
			callCount++
			return awsclient.KinesisRecordsPage{
				Records:           []awsclient.KinesisRecord{{SequenceNumber: "s", PartitionKey: "pk", Data: []byte("d"), ApproximateArrivalTimestamp: time.Now()}},
				NextShardIterator: "next-" + it,
			}, nil
		},
	}
	src := &streams.KinesisSource{
		Client:       stub,
		StreamName:   "s",
		Shards:       []string{"shard-0"},
		IteratorType: awsclient.KinesisIteratorTypeLatest,
	}

	src.Fetch(context.Background(), streams.Window{}, nil) //nolint:errcheck
	// Second Fetch: should use the stored next iterator, not call GetShardIterator again.
	prevCallCount := callCount
	src.Fetch(context.Background(), streams.Window{}, nil) //nolint:errcheck
	if callCount != prevCallCount+1 {
		t.Fatalf("second Fetch called GetRecords %d more times, want 1", callCount-prevCallCount)
	}
}

func TestKinesisSourceFetchPropagatesError(t *testing.T) {
	stub := &kinesisStub{
		recsFn: func(_ string) (awsclient.KinesisRecordsPage, error) {
			return awsclient.KinesisRecordsPage{}, errors.New("throttled")
		},
	}
	src := &streams.KinesisSource{
		Client:       stub,
		StreamName:   "s",
		Shards:       []string{"shard-0"},
		IteratorType: awsclient.KinesisIteratorTypeLatest,
	}
	_, _, err := src.Fetch(context.Background(), streams.Window{}, nil)
	if err == nil {
		t.Fatal("expected error from GetRecords throttle, got nil")
	}
}

func TestKinesisSourceCanFollow(t *testing.T) {
	src := &streams.KinesisSource{Client: &kinesisStub{}}
	if !src.CanFollow() {
		t.Error("KinesisSource.CanFollow() should return true")
	}
}

func TestKinesisRecordToStreamSummaryTruncation(t *testing.T) {
	// A long record body should be truncated at 120 chars with ellipsis.
	longBody := string(make([]byte, 200))
	for i := range []byte(longBody) {
		longBody = longBody[:i] + "x" + longBody[i+1:]
	}
	stub := &kinesisStub{
		recsFn: func(_ string) (awsclient.KinesisRecordsPage, error) {
			return awsclient.KinesisRecordsPage{
				Records: []awsclient.KinesisRecord{{
					SequenceNumber:              "seq",
					PartitionKey:                "pk",
					Data:                        []byte(longBody),
					ApproximateArrivalTimestamp: time.Now(),
				}},
				NextShardIterator: "next",
			}, nil
		},
	}
	src := &streams.KinesisSource{
		Client:       stub,
		StreamName:   "s",
		Shards:       []string{"shard-0"},
		IteratorType: awsclient.KinesisIteratorTypeLatest,
	}
	evts, _, _ := src.Fetch(context.Background(), streams.Window{}, nil)
	if len(evts) != 1 {
		t.Fatalf("got %d events, want 1", len(evts))
	}
	if len([]rune(evts[0].Summary)) > 121 { // 120 + optional ellipsis
		t.Errorf("Summary too long: %d chars (body was %d)", len([]rune(evts[0].Summary)), len(longBody))
	}
	// Detail carries the full body.
	if evts[0].Detail != longBody {
		t.Errorf("Detail = %d chars, want %d", len(evts[0].Detail), len(longBody))
	}
}
