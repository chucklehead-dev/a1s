# metrics.tape — CloudWatch metrics pane: switch to Lambda functions (which
# have a full 2x2 chart catalog), select a row, press `M` to open the metrics
# pane, widen the time range with `]`, then escape.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds CloudWatch metric series
# for Lambda (Invocations, Errors, Duration, Throttles) so the charts populate
# against the mock.

Output docs/demo/metrics.gif
Output .tmp/vhs-demo/frames/metrics.txt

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

# Establish the resource list (Lambda functions — the demo world's secondary
# type, available via its alias).
Sleep 2s

# Switch to Lambda functions via the command palette.
Type ":"
Sleep 800ms
Type "lambda-function"
Sleep 800ms
Enter
Sleep 4s

# Open the metrics pane on the selected Lambda row.
Type "M"
Sleep 4s

# Widen the time range from 1h to 3h.
Type "["
Sleep 2.5s

# Widen again to 24h.
Type "["
Sleep 2.5s

# Close the metrics pane.
Escape
Sleep 2s
