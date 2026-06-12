# tags.tape — bulk tag editing and the tag column: mark two rows, `T` opens
# the tag editor, add Team=demo, confirm, then `c` opens the column picker and
# `t` adds a tag:Team column showing the new values.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh.

Output docs/demo/tags.gif
Output .tmp/vhs-demo/frames/tags.txt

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

# Mark two rows.
Space
Sleep 800ms
Down
Sleep 300ms
Space
Sleep 1.2s

# Open the tag editor with T.
Type "T"
Sleep 2s

# Fill in the tag key: Team.
Type "Team"
Sleep 600ms
Tab
Sleep 400ms

# Fill in the value: demo.
Type "demo"
Sleep 800ms
Enter
Sleep 2.5s

# Confirm the tag batch (the confirmation overlay lists the two affected rows).
Type "y"
Sleep 5s

# Open the column picker to add a tag:Team column.
Type "c"
Sleep 2s

# Navigate to the tag-column input (press `t` from within the picker).
Type "t"
Sleep 1.5s
Type "Team"
Sleep 800ms
Enter
Sleep 2s

# tag:Team is now marked; apply the column picker to show the values.
Enter
Sleep 2.5s
