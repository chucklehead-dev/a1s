# picker-filter.tape — live `/` filtering inside the region-scope picker: from
# a fresh config, create an SDK credential, open the scopes table, begin a
# region scope (`r`), pick the credential, then in the region picker press `/`
# to filter the long region list live, narrowing to the `eu-` regions before
# marking and applying.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. Uses a1s_demo_fresh (its own empty config),
# mirroring scopes.tape's first-run flow.

Output docs/demo/picker-filter.gif
Output .tmp/vhs-demo/frames/picker-filter.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "source tests/vhs/.demo-env.sh && a1s_demo_fresh"
Enter
Sleep 4s
Show

# Fresh config: the empty credentials table.
Sleep 2s

# Create an SDK-profile credential.
Type "s"
Sleep 1.5s
Type "demo"
Sleep 500ms
Tab
Sleep 300ms
Type "a1s-mock"
Sleep 1s
Enter
Sleep 2s

# Over to the scopes table via the command palette.
Type ":"
Sleep 800ms
Type "scopes"
Sleep 800ms
Enter
Sleep 1.5s

# Begin a region scope: pick the credential, landing in the region picker.
Type "r"
Sleep 1.5s
Enter
Sleep 2.5s

# Open the live filter with `/` and narrow the long region list to `eu-`.
Type "/"
Sleep 800ms
Type "eu-"
Sleep 1.8s

# Commit the filter with enter; only the eu- regions remain.
Enter
Sleep 1.5s

# Mark two of the filtered regions and apply.
Space
Sleep 700ms
Down
Sleep 300ms
Space
Sleep 1.2s
Enter
Sleep 3s
