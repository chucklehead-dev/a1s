# ingest-admin-repair.tape — README ingest incident, admin repair chapter:
# edit the execution policy, invoke the Lambda processor, then verify the S3
# processed output appears.
#
# Run from the repo root:
#   vhs tests/vhs/tapes/ingest-admin-repair.tape

Output docs/demo/ingest-admin-repair.gif
Output .tmp/vhs-demo/frames/ingest-admin-repair.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "tests/vhs/start-demo-world.sh --demo-story ingest >/tmp/a1s-ingest-admin-start.log 2>&1 && source tests/vhs/.demo-env.sh && a1s_demo --readonly=false"
Enter
Sleep 8s
Show

# Open the execution policy in dev-admin.
Sleep 2s
Type ":"
Sleep 600ms
Type "execution-policy dev-admin"
Sleep 600ms
Enter
Sleep 3s
Type "/"
Sleep 400ms
Type "s3-processed"
Sleep 600ms
Enter
Sleep 800ms
Enter
Sleep 2s

# Edit the policy YAML: duplicate s3:GetObject and change the copy to
# s3:PutObject.
Type "e"
Sleep 3s
Type "/s3:GetObject"
Sleep 600ms
Enter
Sleep 600ms
Type "yyp"
Sleep 600ms
Type ":s/Get/Put/"
Sleep 600ms
Enter
Sleep 600ms
Type ":wq"
Sleep 600ms
Enter
Sleep 3s

# Confirm the diff and wait for the update to settle.
Type "y"
Sleep 5s
Escape
Sleep 1s

# Invoke the processor with the uploaded S3 object.
Type ":"
Sleep 600ms
Type "lambda dev-admin"
Sleep 600ms
Enter
Sleep 3s
Type "/"
Sleep 400ms
Type "s3-p"
Sleep 500ms
Enter
Sleep 800ms
Type "i"
Sleep 3s
Type "ci{"
Sleep 400ms
Type '"bucket":"customer-ingest-dev","key":"incoming/order-042.json"'
Sleep 600ms
Escape
Sleep 400ms
Type ":wq"
Sleep 600ms
Enter
Sleep 2.5s
Type "y"
Sleep 4s

# Show the success log from the invoke result.
Type "l"
Sleep 3.5s
Escape
Sleep 1.5s
