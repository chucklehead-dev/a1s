# invoke.tape — Lambda invoke flow: switch to Lambda functions, press `i` on a
# row to open the payload editor, add a key to the stub JSON, save, confirm,
# and view the result (the mock echoes the payload back). Then press `l` to
# jump to the function's CloudWatch logs from the result view.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. EDITOR=vim comes from .demo-env.sh. The demo
# world seeds a Lambda function fixture for each generated row so the mock can
# respond to lambda:Invoke.

Output docs/demo/invoke.gif
Output .tmp/vhs-demo/frames/invoke.txt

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

# Switch to Lambda functions via the command palette.
Type ":"
Sleep 800ms
Type "lambda-function"
Sleep 800ms
Enter
Sleep 4s

# Open the invoke payload editor on the selected row.
Type "i"
Sleep 4s

# In vim: replace the contents of {} with a key/value pair.
# `ci{` deletes inside the braces and enters insert mode.
Type 'ci{'
Sleep 400ms
Type '"action": "ping"'
Sleep 600ms
Escape
Sleep 400ms

# Save and quit vim.
Type ":wq"
Sleep 600ms
Enter

# The confirm modal: shows function name, payload, and danger prompt.
Sleep 2.5s

# Confirm the invocation.
Type "y"
Sleep 4s

# The result view: mock echoes the payload (200, "action": "ping").
# Press `l` to jump to the function's CloudWatch logs.
Type "l"
Sleep 4s

# Close the log pane.
Escape
Sleep 2s
