# theme.tape — live skin switching: `:theme catppuccin-latte` lights up the
# warm palette, then `:theme default` restores the terminal default.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh.

Output docs/demo/theme.gif
Output .tmp/vhs-demo/frames/theme.txt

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

# Switch to Catppuccin Latte via the command palette.
Type ":"
Sleep 800ms
Type "theme catppuccin-latte"
Sleep 800ms
Enter
Sleep 2.5s

# Switch back to default.
Type ":"
Sleep 800ms
Type "theme default"
Sleep 800ms
Enter
Sleep 2s
