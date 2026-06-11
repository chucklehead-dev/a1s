package kinesis

import "github.com/chucklehead-dev/a1s/internal/awsclient"

// ShardsMsg delivers the result of a ListShards call. Gen guards against
// stale deliveries (shard table was closed/reopened before the call returned).
type ShardsMsg struct {
	Gen    int
	Shards []awsclient.KinesisShard
	Err    error
}
