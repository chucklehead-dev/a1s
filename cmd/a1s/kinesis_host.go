package main

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/app/streams"
	svckinesis "github.com/chucklehead-dev/a1s/internal/app/svc/kinesis"
)

// Compile-time assertion that *model implements svckinesis.Host.
var _ svckinesis.Host = (*model)(nil)

func (m *model) CloseKinesisOverlay() { m.closeOverlay() }

// kinesisShardAdapter binds the kinesis shard table (which takes svckinesis.Host)
// onto the registry's screenController contract, constructed per-lookup from
// the passed model.
type kinesisShardAdapter struct{ m *model }

var _ screenController = kinesisShardAdapter{}

func (a kinesisShardAdapter) update(m *model, msg tea.Msg) tea.Cmd {
	// Handle ShardsMsg from the loader.
	if shardsMsg, ok := msg.(svckinesis.ShardsMsg); ok {
		return m.kinesisTable.HandleShards(m, shardsMsg)
	}
	// Let the shard table handle keys; if unhandled, check for tail-start.
	cmd, handled := m.kinesisTable.UpdateShardTable(m, msg)
	if handled {
		return cmd
	}
	// The shard table returns handled=false on enter to let us start the tail.
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if keyMsg.String() == "enter" {
			return m.startKinesisTail()
		}
	}
	return nil
}

func (a kinesisShardAdapter) view(m *model) string {
	return m.kinesisTable.ShardTableView()
}

func (a kinesisShardAdapter) setSize(w, h int) {
	a.m.kinesisTable.Table.SetSize(w, h)
}

func (a kinesisShardAdapter) helpBindings(m *model) []key.Binding {
	return m.kinesisTable.ShardTableHelpBindings()
}

// SetBusy, SetStatus are already on *model (satisfying the Host interface via
// the shared shell_status.go implementation).

// openKinesisShardTable opens the shard table overlay for the given stream.
// It resolves the Kinesis client from the origin scope at open time (origin-
// scope discipline), exactly as the streams and invoke clusters do.
func (m *model) openKinesisShardTable(streamName string) tea.Cmd {
	if m.aws == nil {
		return nil
	}
	client := m.aws.kinesisAdapter()
	load := m.kinesisTable.OpenShardTable(m, client, streamName)
	m.setOverlay(overlayKinesisShards)
	m.status = ""
	return load
}

// startKinesisTail opens the stream pane on the marked/selected shards of the
// current shard table, using the configured iterator type.
func (m *model) startKinesisTail() tea.Cmd {
	t := &m.kinesisTable.Table
	shards := t.MarkedShardIDs()
	if len(shards) == 0 {
		return nil
	}
	src := &streams.KinesisSource{
		Client:        m.aws.kinesisAdapter(),
		StreamName:    t.StreamName,
		Shards:        shards,
		IteratorType:  t.IteratorType,
		AfterSequence: t.AfterSequence,
	}
	// Close the shard table overlay and open the stream pane.
	m.kinesisTable.CloseShardTable(m)
	return m.openEventStream(streams.KindKinesis, src, t.StreamName)
}
