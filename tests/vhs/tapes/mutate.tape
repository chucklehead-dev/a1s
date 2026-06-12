# mutate.tape — a real write through CloudControl against the mutating mock
# world: `+` opens a schema-derived YAML skeleton in vim, the create is
# confirmed with `y`, the request status polls to SUCCESS, and the refreshed
# list shows the new row.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. EDITOR=vim comes from .demo-env.sh.

Output docs/demo/mutate.gif
Output .tmp/vhs-demo/frames/mutate.txt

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

# The resource list, then the create flow.
Sleep 2s
Type "+"
Sleep 3s

# Name the new log group in the schema-derived skeleton.
Type "/^LogGroupName"
Sleep 800ms
Enter
Sleep 800ms
Type 'ci"'
Sleep 400ms
Type "analytics-events"
Sleep 800ms
Escape
Sleep 800ms
Type ":wq"
Sleep 600ms
Enter

# Review the create summary and submit.
Sleep 3s
Type "y"

# CloudControl accepts the request and the status poll reaches SUCCESS; the
# list reloads with the new row.
Sleep 6s

# Find it: filter down to the new resource.
Type "/"
Sleep 500ms
Type "analytics"
Sleep 1.5s
Enter
Sleep 2.5s
