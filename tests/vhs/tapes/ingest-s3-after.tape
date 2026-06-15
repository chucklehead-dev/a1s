# ingest-s3-after.tape — README ingest incident, final verification chapter:
# after the policy repair and Lambda invoke, open the ingest bucket in
# read-only mode and show processed/order-042.json.
#
# Run from the repo root:
#   vhs tests/vhs/tapes/ingest-s3-after.tape

Output docs/demo/ingest-s3-after.gif
Output .tmp/vhs-demo/frames/ingest-s3-after.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "tests/vhs/start-demo-world.sh --demo-story ingest >/tmp/a1s-ingest-s3-after-start.log 2>&1 && source tests/vhs/.demo-env.sh && tests/vhs/scripts/prepare-ingest-after.sh && a1s_demo --readonly"
Enter
Sleep 8s
Show

# Open the ingest bucket through the read-only scope.
Sleep 2s
Type ":"
Sleep 600ms
Type "buckets dev-ro"
Sleep 600ms
Enter
Sleep 3s
Type "/"
Sleep 400ms
Type "customer-ingest-dev"
Sleep 600ms
Enter
Sleep 600ms
Enter
Sleep 3s

# Filter to the processed prefix and drill into it.
Type "/"
Sleep 400ms
Type "processed"
Sleep 600ms
Enter
Sleep 2s
Enter
Sleep 3s
