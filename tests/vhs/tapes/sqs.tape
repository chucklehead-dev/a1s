# sqs.tape — SQS poll modal: switch to SQS queues, press `p` to open the poll
# form, receive messages, and peek a message body. The receiveCount increment
# warning is visible in the results table header.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds AWS::SQS::Queue rows
# (demo-jobs and demo-notifications) with seeded messages so the poll form
# immediately returns results.

Output docs/demo/sqs.gif
Output .tmp/vhs-demo/frames/sqs.txt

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

# Switch to SQS queues via the command palette.
Type ":"
Sleep 800ms
Type "sqs-queue"
Sleep 800ms
Enter
Sleep 4s

# Open the SQS poll modal on the first queue row with `p`.
Type "p"
Sleep 3.5s

# The poll form shows messages / wait / visibility fields.
# Accept the defaults and submit.
Enter
Sleep 3.5s

# The results table shows messages with receiveCount incremented warning.
# Move down to the second message.
Down
Sleep 800ms

# Close the poll modal.
Escape
Sleep 2s
