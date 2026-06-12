# browse.tape — the core browse loop: a populated resource list, row marks,
# live filtering, the column picker, and the YAML detail view.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh.

Output docs/demo/browse.gif
Output .tmp/vhs-demo/frames/browse.txt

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

# Mark rows: a single mark, then a range, then clear.
Space
Sleep 800ms
Down
Sleep 300ms
Down
Sleep 300ms
Ctrl+Space
Sleep 1.5s
Ctrl+\
Sleep 1s

# Live filter: only the prod row survives.
Type "/"
Sleep 500ms
Type "prod"
Sleep 1.5s
Enter
Sleep 1.5s

# Clear the filter again.
Type "/"
Sleep 500ms
Backspace 4
Sleep 800ms
Enter
Sleep 1s

# Column picker: toggle an unmarked column on and apply.
Type "c"
Sleep 2s
Down
Sleep 300ms
Down
Sleep 300ms
Down
Sleep 300ms
Down
Sleep 300ms
Down
Sleep 300ms
Space
Sleep 1.2s
Enter
Sleep 2s

# Detail view: YAML of the selected resource (it fits the screen), and back.
Enter
Sleep 3.5s
Escape
Sleep 2s
