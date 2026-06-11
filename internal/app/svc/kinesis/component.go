package kinesis

// Component read methods — the "free direction" exports read by the shell.
// These live separately from the state-mutating handlers so they cannot
// accidentally cross the Host boundary.

// IsLoading reports whether the cluster has an outstanding AWS call.
func (c *Component) IsLoading() bool {
	return c.Table.Loading
}

// StreamName returns the stream name currently displayed in the shard table.
func (c *Component) StreamName() string {
	return c.Table.StreamName
}

// ActivityText is a one-line summary for the status bar while the shard
// table overlay is open.
func (c *Component) ActivityText() string {
	if c.Table.Loading {
		return "listing shards for " + c.Table.StreamName + "…"
	}
	if c.Table.Err != "" {
		return "shard listing failed"
	}
	marked := 0
	for _, s := range c.Table.Shards {
		if s.Marked {
			marked++
		}
	}
	if marked > 0 {
		return shardCountSuffix(marked, "marked")
	}
	return shardCountSuffix(len(c.Table.Shards), "shard") + " in " + c.Table.StreamName
}

func shardCountSuffix(n int, label string) string {
	if n == 1 {
		return "1 " + label
	}
	s := label + "s"
	return itoa(n) + " " + s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
