# kinesis.tape — Kinesis shard tailer: switch to Kinesis streams, drill into
# a stream (enter) to open the shard table, start tailing from TRIM_HORIZON
# to see seeded records, then decode a record body with `d`.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds two streams
# (demo-events, demo-logs) with two shards each and five records per shard.

Output docs/demo/kinesis.gif
Output .tmp/vhs-demo/frames/kinesis.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "source tests/vhs/.demo-env.sh && a1s_demo"
Enter
Sleep 5s
Show

# Establish the resource list.
Sleep 2s

# Switch to Kinesis streams via the command palette.
Type ":"
Sleep 800ms
Type "kinesis-stream"
Sleep 800ms
Enter
Sleep 4s

# Drill into the first stream to open the shard table.
Enter
Sleep 3s

# The shard table shows shardId-000000000000 and shardId-000000000001.
# Switch iterator to TRIM_HORIZON so seeded records are visible.
Type "t"
Sleep 800ms

# Start tailing (enter — picks cursor shard if nothing marked).
Enter
Sleep 4s

# The event-stream pane shows seeded records.
# Select the first record and decode its body with `d`.
Type "d"
Sleep 3s

# The peek overlay shows the decoded JSON body. Close peek.
Escape
Sleep 1.5s

# Close the event-stream pane.
Escape
Sleep 2s

# Close the shard table overlay.
Escape
Sleep 2s
