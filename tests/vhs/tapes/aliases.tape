# aliases.tape — in-app resource-type alias editing: open the `:aliases` table
# (seeded with the demo world's six aliases), `+` adds a new alias, `enter`
# edits an existing one, and `ctrl+d` removes it with a confirm step.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo config seeds resourceTypeAliases
# (dynamo-table, kinesis-stream, lambda-function, logs-loggroup, s3-bucket,
# sqs-queue), so the table opens populated.

Output docs/demo/aliases.gif
Output .tmp/vhs-demo/frames/aliases.txt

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

# Open the aliases table via the command palette.
Type ":"
Sleep 800ms
Type "aliases"
Sleep 800ms
Enter
Sleep 2.5s

# Add a new alias with `+`: the blank Add Alias prompt (Alias / Resource Type).
Type "+"
Sleep 1.5s
Type "fn"
Sleep 600ms
Tab
Sleep 400ms
Type "AWS::Lambda::Function"
Sleep 1s
Enter
Sleep 2.5s

# Edit an existing alias with `enter`: the prompt pre-fills the selected row.
# Clear the Resource Type field and retype it to point the alias somewhere new.
Enter
Sleep 1.5s
Tab
Sleep 400ms
Backspace 21
Sleep 400ms
Type "AWS::S3::Bucket"
Sleep 1s
Enter
Sleep 2.5s

# Remove the selected alias with `ctrl+d`: the confirm prompt (enter / esc).
Ctrl+D
Sleep 2s
Enter
Sleep 2.5s
