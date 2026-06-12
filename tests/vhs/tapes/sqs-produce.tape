# sqs-produce.tape — SQS poll-results save + produce-from-file: switch to SQS,
# `p` polls and receives messages, `ctrl+s` saves the selected message body to
# a typed path, then `U` sends a NEW message whose body is a picked local file.
#
# This tape MUTATES the in-memory mock world (the `U` send adds a message), so
# it records last among the demo-world tapes (after mutate.tape ordering rules).
#
# Setup (hidden): a clean $HOME holding one source file (demo-message.json) so
# the shared file picker — which opens at $HOME — shows exactly that file as the
# first selectable entry. The demo config/cache/AWS paths are absolute (env +
# --config-dir flags), so the HOME override only steers the picker.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds AWS::SQS::Queue rows
# (demo-jobs, demo-notifications, both standard/non-FIFO) with seeded messages
# so the poll form returns results immediately.

Output docs/demo/sqs-produce.gif
Output .tmp/vhs-demo/frames/sqs-produce.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type `HOME="$(mktemp -d "${TMPDIR:-/tmp}/a1s-sqs-home-XXXXXX")"`
Enter
Type `printf '{"order":"demo-42","status":"queued"}\n' > "$HOME/demo-message.json"`
Enter
# Clear any prior save target — editbuf.WriteNewFile is O_EXCL (won't overwrite).
Type `rm -f /tmp/saved-body.json`
Enter
Type "source tests/vhs/.demo-env.sh && a1s_demo"
Enter
Sleep 5s
Show

# Establish the resource list.
Sleep 2s

# Switch to SQS queues via the command palette.
Type ":"
Sleep 800ms
Type "sqs-queue"
Sleep 800ms
Enter
Sleep 4s

# Open the SQS poll modal on the first queue row with `p`, accept defaults.
Type "p"
Sleep 3s
Enter
Sleep 3.5s

# Save the selected message body to a local file with `ctrl+s`: a path prompt
# pre-fills a default filename. Clear it and save to a /tmp path so the
# recording leaves no artifact in the repo root.
Ctrl+S
Sleep 2.5s
Ctrl+U
Sleep 300ms
Type "/tmp/saved-body.json"
Sleep 1s
Enter
Sleep 2.5s

# Produce a NEW message from a local file with `U`: the shared file picker
# opens at the (clean) $HOME showing demo-message.json. Select it with enter;
# the standard queue sends immediately (no FIFO group prompt).
Type "U"
Sleep 2.5s
Enter
Sleep 3.5s

# Close the poll modal.
Escape
Sleep 2s
