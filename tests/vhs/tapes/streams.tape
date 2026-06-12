# streams.tape — event streams: `l` on a log group row opens its CloudWatch
# Logs pane, `f` engages follow mode briefly, `esc` closes the pane, then `H`
# opens the CloudTrail history pane for the same row.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds log and trail events for
# the active log group type.

Output docs/demo/streams.gif
Output .tmp/vhs-demo/frames/streams.txt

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

# Open the CloudWatch Logs pane for the selected row.
Type "l"
Sleep 4s

# Follow mode: `f` starts live follow.
Type "f"
Sleep 2.5s

# Escape follow mode and close the logs pane.
Escape
Sleep 1.5s

# Open the CloudTrail history pane with `H`.
Type "H"
Sleep 4s

# Close the history pane.
Escape
Sleep 2s
