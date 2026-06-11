package kinesis_test

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/svc/kinesis"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// --- stub client ---

type stubKinesis struct {
	shards      []awsclient.KinesisShard
	shardsErr   error
	iterators   map[string]string // shardID → iterator to return
	iteratorErr error
	records     map[string]awsclient.KinesisRecordsPage // iterator → page
	recordsErr  error
	putCalled   bool
	putErr      error
}

func (s *stubKinesis) ListShards(_ context.Context, _ string) ([]awsclient.KinesisShard, error) {
	return s.shards, s.shardsErr
}

func (s *stubKinesis) GetShardIterator(_ context.Context, _, shardID string, _ awsclient.KinesisIteratorType, _ string, _ time.Time) (string, error) {
	if s.iteratorErr != nil {
		return "", s.iteratorErr
	}
	if it, ok := s.iterators[shardID]; ok {
		return it, nil
	}
	return "iter-" + shardID, nil
}

func (s *stubKinesis) GetRecords(_ context.Context, iterator string, _ int) (awsclient.KinesisRecordsPage, error) {
	if s.recordsErr != nil {
		return awsclient.KinesisRecordsPage{}, s.recordsErr
	}
	if page, ok := s.records[iterator]; ok {
		return page, nil
	}
	return awsclient.KinesisRecordsPage{NextShardIterator: "next-" + iterator}, nil
}

func (s *stubKinesis) PutRecord(_ context.Context, _, _ string, _ []byte) error {
	s.putCalled = true
	return s.putErr
}

// --- Host stub ---

type fakeHost struct {
	status string
	busy   bool
	closed bool
}

func (h *fakeHost) SetStatus(s string)     { h.status = s }
func (h *fakeHost) SetBusy(b bool) tea.Cmd { h.busy = b; return nil }
func (h *fakeHost) CloseKinesisOverlay()   { h.closed = true }

// --- tests ---

func newComponent() kinesis.Component {
	return kinesis.New(kinesis.Options{
		Keys:   keys.Default(),
		Styles: theme.FromPalette(theme.Default),
	})
}

func TestShardTableMarkToggle(t *testing.T) {
	c := newComponent()
	c.Table.Shards = []kinesis.ShardRef{
		{ShardID: "shard-0"},
		{ShardID: "shard-1"},
		{ShardID: "shard-2"},
	}
	c.Table.Cursor = 1
	c.Table.ToggleMark()
	if !c.Table.Shards[1].Marked {
		t.Fatal("shard at cursor should be marked after ToggleMark")
	}
	c.Table.ToggleMark()
	if c.Table.Shards[1].Marked {
		t.Fatal("shard at cursor should be unmarked after second ToggleMark")
	}
}

func TestShardTableMoveCursor(t *testing.T) {
	c := newComponent()
	c.Table.Shards = []kinesis.ShardRef{{ShardID: "s0"}, {ShardID: "s1"}, {ShardID: "s2"}}
	c.Table.MoveCursor(2)
	if c.Table.Cursor != 2 {
		t.Fatalf("cursor = %d, want 2", c.Table.Cursor)
	}
	// Clamp past end.
	c.Table.MoveCursor(10)
	if c.Table.Cursor != 2 {
		t.Fatalf("cursor should clamp to 2, got %d", c.Table.Cursor)
	}
	// Clamp before start.
	c.Table.MoveCursor(-20)
	if c.Table.Cursor != 0 {
		t.Fatalf("cursor should clamp to 0, got %d", c.Table.Cursor)
	}
}

func TestMarkedShardIDsFallsBackToCursor(t *testing.T) {
	c := newComponent()
	c.Table.Shards = []kinesis.ShardRef{{ShardID: "s0"}, {ShardID: "s1"}}
	c.Table.Cursor = 1
	ids := c.Table.MarkedShardIDs()
	if len(ids) != 1 || ids[0] != "s1" {
		t.Fatalf("MarkedShardIDs without marks = %v, want [s1]", ids)
	}

	// When marks are set, returns marked shards.
	c.Table.Shards[0].Marked = true
	ids = c.Table.MarkedShardIDs()
	if len(ids) != 1 || ids[0] != "s0" {
		t.Fatalf("MarkedShardIDs with marks = %v, want [s0]", ids)
	}
}

func TestHandleShardsStaleDropped(t *testing.T) {
	c := newComponent()
	c.Table.Gen = 2
	h := &fakeHost{}
	// Deliver a stale result (gen=1 < current gen=2).
	c.HandleShards(h, kinesis.ShardsMsg{Gen: 1, Shards: []awsclient.KinesisShard{{ShardID: "s0"}}})
	if len(c.Table.Shards) != 0 {
		t.Fatal("stale ShardsMsg should not update Table.Shards")
	}
}

func TestHandleShardsCurrentApplied(t *testing.T) {
	c := newComponent()
	c.Table.Gen = 1
	c.Table.Loading = true
	h := &fakeHost{}
	c.HandleShards(h, kinesis.ShardsMsg{
		Gen: 1,
		Shards: []awsclient.KinesisShard{
			{ShardID: "shard-000"},
			{ShardID: "shard-001", ParentShardID: "shard-000"},
		},
	})
	if len(c.Table.Shards) != 2 {
		t.Fatalf("Table.Shards = %d, want 2", len(c.Table.Shards))
	}
	if c.Table.Shards[1].ParentShardID != "shard-000" {
		t.Errorf("ParentShardID = %q, want shard-000", c.Table.Shards[1].ParentShardID)
	}
	if c.Table.Loading {
		t.Error("Loading should be false after HandleShards")
	}
}

func TestHandleShardsError(t *testing.T) {
	c := newComponent()
	c.Table.Gen = 1
	h := &fakeHost{}
	c.HandleShards(h, kinesis.ShardsMsg{Gen: 1, Err: errors.New("access denied")})
	if c.Table.Err == "" {
		t.Error("Table.Err should be set after error ShardsMsg")
	}
}

func TestActivityText(t *testing.T) {
	c := newComponent()
	c.Table.StreamName = "my-stream"
	c.Table.Shards = []kinesis.ShardRef{{ShardID: "s0"}, {ShardID: "s1"}}
	got := c.ActivityText()
	if got == "" {
		t.Error("ActivityText should not be empty")
	}
}
