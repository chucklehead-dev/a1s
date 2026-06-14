# profile-picker.tape — SDK profile discovery: launch from a fresh a1s config
# with custom AWS shared config/credentials files, open the SDK profile picker
# with `s`, mark two discovered profiles, and create credentials from them.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The hidden setup overrides AWS_CONFIG_FILE and
# AWS_SHARED_CREDENTIALS_FILE for this launch only so the picker has several
# deterministic profiles to discover.

Output docs/demo/profile-picker.gif
Output .tmp/vhs-demo/frames/profile-picker.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type `DEMO_AWS_DIR="$(mktemp -d "${TMPDIR:-/tmp}/a1s-profiles-XXXXXX")"`
Enter
Type `printf '[profile dev-readonly]\nregion = us-east-1\noutput = json\n\n[profile prod-audit]\nregion = us-west-2\noutput = json\n\n[profile sandbox-admin]\nregion = eu-west-1\noutput = json\n' > "$DEMO_AWS_DIR/config"`
Enter
Type `printf '[dev-readonly]\naws_access_key_id = DEVREADONLYKEY\naws_secret_access_key = DEVREADONLYSECRET\n\n[prod-audit]\naws_access_key_id = PRODAUDITKEY\naws_secret_access_key = PRODAUDITSECRET\n\n[sandbox-admin]\naws_access_key_id = SANDBOXADMINKEY\naws_secret_access_key = SANDBOXADMINSECRET\n' > "$DEMO_AWS_DIR/credentials"`
Enter
Type `source tests/vhs/.demo-env.sh && AWS_CONFIG_FILE="$DEMO_AWS_DIR/config" AWS_SHARED_CREDENTIALS_FILE="$DEMO_AWS_DIR/credentials" a1s_demo_fresh`
Enter
Sleep 4s
Show

# Fresh config: empty credentials table. Open the SDK profile picker.
Sleep 2s
Type "s"
Sleep 3s

# Mark two discovered profiles and create SDK credentials.
Space
Sleep 700ms
Down
Sleep 400ms
Space
Sleep 1s
Enter
Sleep 3s
