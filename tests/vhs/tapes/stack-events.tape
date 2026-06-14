# stack-events.tape — CloudFormation stack event history: switch to demo
# CloudFormation stacks, press enter on a stack row to open DescribeStackEvents
# history, then enter again to peek the selected event detail including status
# reason.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds AWS::CloudFormation::Stack
# rows and deterministic stack event fixtures for the shared event-stream pane.

Output docs/demo/stack-events.gif
Output .tmp/vhs-demo/frames/stack-events.txt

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

# Switch to the demo stack rows via the command palette.
Sleep 2s
Type ":"
Sleep 800ms
Type "cloudformation-stacks"
Sleep 800ms
Enter
Sleep 4s

# Open the stack event history pane.
Enter
Sleep 4s

# Peek the selected event detail, where status reason is visible.
Enter
Sleep 2.5s

# Return to the event table, then close the pane.
Escape
Sleep 1s
Escape
Sleep 2s
