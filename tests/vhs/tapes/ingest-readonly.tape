# ingest-readonly.tape — README ingest incident, read-only chapter: start from
# the alarm, inspect the empty S3 processed prefix, diagnose Lambda errors via
# metrics and logs, and show the read-only mutation guard.
#
# Run from the repo root:
#   vhs tests/vhs/tapes/ingest-readonly.tape

Output docs/demo/ingest-readonly.gif
Output .tmp/vhs-demo/frames/ingest-readonly.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "tests/vhs/start-demo-world.sh --demo-story ingest >/tmp/a1s-ingest-readonly-start.log 2>&1 && source tests/vhs/.demo-env.sh && a1s_demo --readonly"
Enter
Sleep 8s
Show

# Establish the resource list in dev-ro.
Sleep 2s

# Open the alarm stream and peek the event detail.
Type ":"
Sleep 600ms
Type "alarms"
Sleep 600ms
Enter
Sleep 3s
Enter
Sleep 2.5s
Escape
Sleep 1s
Escape
Sleep 1s

# Open the ingest bucket and show incoming/ plus the empty processed/ prefix.
Type ":"
Sleep 600ms
Type "buckets dev-ro"
Sleep 600ms
Enter
Sleep 3s
Type "/"
Sleep 400ms
Type "customer-ingest-dev"
Sleep 600ms
Enter
Sleep 600ms
Enter
Sleep 3s

# incoming/ and processed/ are both visible; processed/ has no output object yet.
Escape
Sleep 1s

# Switch to Lambda, filter to the processor, and show the read-only guard.
Type ":"
Sleep 600ms
Type "lambda dev-ro"
Sleep 600ms
Enter
Sleep 3s
Type "/"
Sleep 400ms
Type "s3-p"
Sleep 500ms
Enter
Sleep 800ms
Type "i"
Sleep 2s

# Metrics show recent Errors.
Type "M"
Sleep 3.5s
Escape
Sleep 1s

# Logs show the access-denied root cause.
Type "l"
Sleep 3.5s
Escape
Sleep 1.5s
