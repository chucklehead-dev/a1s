package main

// Kinesis shard tailer entry points: the `enter` row action on
// AWS::Kinesis::Stream rows (opens the shard table), and the `p` (produce)
// action while the stream pane is showing Kinesis records.

import (
	tea "charm.land/bubbletea/v2"

	svckinesis "github.com/chucklehead-dev/a1s/internal/app/svc/kinesis"
)

// kinesisStreamAvailable reports whether the current row is a Kinesis stream
// row with an identifier available for the shard table action.
func (m *model) kinesisStreamAvailable() bool {
	if m.state != screenResourceList || m.aws == nil {
		return false
	}
	if m.aws.typeName != svckinesis.TargetTypeName {
		return false
	}
	return m.browse.List.SelectedID() != ""
}

// openKinesisShards is the Factory for the Kinesis shard-table action.
// It resolves the stream name from the selected row identifier and opens the
// shard table overlay.
func (m *model) openKinesisShards() (tea.Cmd, bool) {
	if !m.kinesisStreamAvailable() {
		return nil, false
	}
	ref := m.browse.List.SelectedRef(m).WithScopeFallback(m.browseScope())
	if ref.Identifier == "" {
		return nil, false
	}
	return m.openKinesisShardTable(ref.Identifier), true
}
