# s3.tape — S3 object browser: switch to buckets via the command palette,
# drill into a bucket (enter), navigate a prefix folder, open a JSON object
# as text, and presign the object URL (Y copies to clipboard).
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds AWS::S3::Bucket rows
# with a nested object tree (README.md, config/app.json, images/logo.bin, …)
# so the drill, open, and presign flows all have content to show.

Output docs/demo/s3.gif
Output .tmp/vhs-demo/frames/s3.txt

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

# Switch to S3 buckets via the command palette.
Type ":"
Sleep 800ms
Type "s3-bucket"
Sleep 800ms
Enter
Sleep 4s

# Drill into the first bucket (a1s-demo-assets) with enter.
Enter
Sleep 3s

# The browser shows root-level objects + the config/ folder prefix.
# Move down to the config/ prefix folder row.
Down
Sleep 500ms

# Drill into config/ prefix.
Enter
Sleep 2.5s

# app.json is selected — open it as text/JSON with `o`.
Type "o"
Sleep 3s

# The object viewer shows the JSON content. Close back.
Escape
Sleep 1.5s

# Back to the config/ listing. Presign the object URL with `Y`.
Type "Y"
Sleep 2s

# The status line shows "presigned URL copied". Navigate back to root.
Escape
Sleep 2s

# Close the S3 browser back to the bucket list.
Escape
Sleep 2s
