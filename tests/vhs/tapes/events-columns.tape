# events-columns.tape — the CloudTrail history pane's pane-local column picker:
# `H` opens the history pane on a log-group row, `c` opens the column picker,
# `space` toggles a column on, `K`/`J` reorder it, `enter` applies, and the
# pane re-renders with the new column set.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world's active type is
# AWS::Logs::LogGroup, which seeds CloudTrail history events so the `H` pane
# populates against the mock.

Output docs/demo/events-columns.gif
Output .tmp/vhs-demo/frames/events-columns.txt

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

# Establish the resource list (log groups).
Sleep 2s

# Open the CloudTrail history pane for the selected row with `H`.
Type "H"
Sleep 4s

# Open the pane-local column picker with `c`.
Type "c"
Sleep 2.5s

# Move down past the marked defaults (Timestamp, Event Name, Username) to the
# first unmarked optional column (Region) and toggle it on with `space`.
Down
Sleep 300ms
Down
Sleep 300ms
Down
Sleep 400ms
Space
Sleep 1.2s

# Reorder the newly-marked column upward with `K` (shift+up).
Type "K"
Sleep 1s

# Apply the new column set with `enter`; the pane re-renders.
Enter
Sleep 3.5s

# Close the history pane.
Escape
Sleep 2s
