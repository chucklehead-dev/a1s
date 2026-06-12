# scopes.tape — the first-run story: an empty config opens on the credentials
# table; create an SDK credential, then region scopes (a group scope appears
# automatically when several regions are marked), and land in the browser.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh.

Output docs/demo/scopes.gif
Output .tmp/vhs-demo/frames/scopes.txt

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

# Over to the (empty) scopes table via the command palette.
Type ":"
Sleep 800ms
Type "scopes"
Sleep 800ms
Enter
Sleep 1.5s

# Region scopes: pick the credential, then mark two regions.
Type "r"
Sleep 1.5s
Enter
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
Sleep 800ms
Down
Sleep 300ms
Down
Sleep 300ms
Space
Sleep 1.2s
Enter
Sleep 2.5s

# Activate the us-east-1 scope: the resource-type picker opens with a clean
# prompt (the stale palette text is cleared on open — fix(a1s) item 14).
# Re-record this tape to capture the updated frame.
Enter
Sleep 1.5s
Type "logs"
Sleep 1.2s
Enter
Sleep 3.5s
