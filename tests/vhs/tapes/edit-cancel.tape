# edit-cancel.tape — the k9s-style $EDITOR edit loop, then thinking better of
# it: `e` opens the live resource in vim, a small change is saved, the diff
# confirmation screen shows the patch, and esc cancels without writing.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. EDITOR=vim comes from .demo-env.sh.

Output docs/demo/edit-cancel.gif
Output .tmp/vhs-demo/frames/edit-cancel.txt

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

# Pick a row and open it in $EDITOR.
Sleep 2s
Down
Sleep 400ms
Type "e"
Sleep 3s

# A small edit in vim: flip DeletionProtectionEnabled.
Type "/DeletionProtectionEnabled"
Sleep 800ms
Enter
Sleep 800ms
Type "$"
Sleep 400ms
Type "ciw"
Sleep 400ms
Type "true"
Sleep 600ms
Escape
Sleep 800ms
Type ":wq"
Sleep 600ms
Enter

# Back in a1s: the diff/confirm screen shows the patch.
Sleep 3s

# Cancel instead of applying.
Escape
Sleep 2.5s
