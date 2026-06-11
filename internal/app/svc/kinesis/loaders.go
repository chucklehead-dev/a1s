package kinesis

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds each AWS call issued by the kinesis cluster.
const CallTimeout = 30 * time.Second

// ListShards issues a ListShards call and returns the result as a ShardsMsg.
func ListShards(client awsclient.KinesisShardLister, streamName string, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		shards, err := client.ListShards(ctx, streamName)
		return ShardsMsg{Gen: gen, Shards: shards, Err: err}
	}
}
