# help.tape — fullscreen help screen: `?` opens the grouped help (General,
# Resource Table, and service sections), scroll down through the content, then
# esc closes back to the resource list.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh.

Output docs/demo/help.gif
Output .tmp/vhs-demo/frames/help.txt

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

# Open the fullscreen help screen.
Type "?"
Sleep 2s

# Scroll through the content to show the grouped sections.
Down
Sleep 400ms
Down
Sleep 400ms
Down
Sleep 400ms
Down
Sleep 400ms
Down
Sleep 400ms
Down
Sleep 400ms
Down
Sleep 600ms

# Close help and return to the resource list.
Escape
Sleep 2s
