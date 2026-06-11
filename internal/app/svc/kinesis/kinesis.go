// Package kinesis is the Kinesis shard-tailer cluster: the shard table
// overlay (ListShards) and the tail action that opens records into the
// stream pane. Follows the carve conventions: a tiny Host facade for
// app-effect writes, exported Component methods for shell reads, and
// async results stale-guarded on the shard table's own generation.
package kinesis

import (
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/app/theme"
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// TargetTypeName is the CloudFormation resource type this cluster handles.
const TargetTypeName = "AWS::Kinesis::Stream"

// Component bundles the cluster's state, embedded once in the root model.
type Component struct {
	Session Session
	Table   ShardTable
}

// Session carries the cluster's construction-stable dependencies.
type Session struct {
	Keys   keys.Map
	Styles theme.Styles
}

// Options are Component construction inputs; all construction-stable.
type Options struct {
	Keys   keys.Map
	Styles theme.Styles
}

// New constructs a Component with zero-value shard table state.
func New(o Options) Component {
	return Component{
		Session: Session{Keys: o.Keys, Styles: o.Styles},
	}
}

// ShardRef is one shard row in the shard table.
type ShardRef struct {
	ShardID       string
	ParentShardID string
	Marked        bool
}

// ShardTable is the shard listing overlay: shards, marks, and the generation
// used to stale-guard async ListShards results.
type ShardTable struct {
	StreamName string
	Shards     []ShardRef
	Cursor     int
	Gen        int
	Loading    bool
	Err        string

	// IteratorType is the currently selected iterator type for the tail.
	IteratorType awsclient.KinesisIteratorType
	// AfterSequence / AtTimestamp carry extra parameters for
	// AT/AFTER_SEQUENCE_NUMBER and AT_TIMESTAMP iterator types.
	AfterSequence string

	w, h int
}

// MarkedShardIDs returns the IDs of marked (selected-for-tail) shards.
// If none are marked, it returns the cursor shard (tail the focused one).
func (t *ShardTable) MarkedShardIDs() []string {
	var marked []string
	for _, s := range t.Shards {
		if s.Marked {
			marked = append(marked, s.ShardID)
		}
	}
	if len(marked) == 0 && len(t.Shards) > 0 {
		i := t.Cursor
		if i >= len(t.Shards) {
			i = len(t.Shards) - 1
		}
		return []string{t.Shards[i].ShardID}
	}
	return marked
}

// ToggleMark marks or unmarks the shard at the cursor.
func (t *ShardTable) ToggleMark() {
	if t.Cursor < 0 || t.Cursor >= len(t.Shards) {
		return
	}
	t.Shards[t.Cursor].Marked = !t.Shards[t.Cursor].Marked
}

// MoveCursor moves the cursor by delta, clamped to valid range.
func (t *ShardTable) MoveCursor(delta int) {
	t.Cursor += delta
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	if len(t.Shards) > 0 && t.Cursor >= len(t.Shards) {
		t.Cursor = len(t.Shards) - 1
	}
}

// SetSize stores available dimensions for the view.
func (t *ShardTable) SetSize(w, h int) {
	t.w = w
	t.h = h
}
