# sso.tape — SSO identity-center setup: create an SSO registration credential,
# set the credentials passphrase, watch device authorization complete against
# the mock (fake verification URL, instant approval), then enumerate
# account/role assignments and create SSO role credentials.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh.

Output docs/demo/sso.gif
Output .tmp/vhs-demo/frames/sso.txt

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
Sleep 1.5s

# Create an SSO registration credential.
Type "r"
Sleep 1.5s
Type "acme"
Sleep 400ms
Tab
Sleep 300ms
Type "https://acme.awsapps.com/start"
Sleep 800ms
Tab
Sleep 600ms
Enter
Sleep 1.5s

# First use of sensitive material: choose the credentials passphrase.
Type "correct-horse-battery"
Sleep 400ms
Tab
Sleep 300ms
Type "correct-horse-battery"
Sleep 800ms
Enter

# Registration + device authorization run against the mock: the modal shows
# the client ID, the verification URL, and the waiting poll until the token
# lands (the mock approves instantly).
Sleep 6s

# Back to the credentials table: the registration row is authorized.
Escape
Sleep 2s

# Enumerate account/role assignments for the registration.
Type "o"
Sleep 2.5s

# Mark both roles and create SSO role credentials.
Space
Sleep 600ms
Down
Sleep 300ms
Space
Sleep 1.2s
Enter
Sleep 3.5s
