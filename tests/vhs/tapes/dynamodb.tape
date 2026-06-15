# dynamodb.tape — DynamoDB query-first viewer: switch to DynamoDB tables via
# the command palette, drill into a table (enter) to open the query form, run a
# PK query (order-001), view item detail, save item JSON with ctrl+s, open the
# create-from-file flow with U, and demonstrate the shift+s scan warning.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world seeds AWS::DynamoDB::Table
# rows with a demo-orders table (PK: orderId / SK: createdAt / GSI: gsi-by-status)
# and three items so the query form has results to show.

Output docs/demo/dynamodb.gif
Output .tmp/vhs-demo/frames/dynamodb.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type `HOME="$(mktemp -d "${TMPDIR:-/tmp}/a1s-dynamo-home-XXXXXX")"`
Enter
Type `printf '{"orderId":"order-004","createdAt":"2024-01-18T12:00:00Z","status":"queued","total":27.25,"customer":"carol"}\n' > "$HOME/demo-order.json"`
Enter
Type `rm -f /tmp/saved-dynamo-item.json`
Enter
Type "source tests/vhs/.demo-env.sh && a1s_demo"
Enter
Sleep 5s
Show

# Establish the resource list.
Sleep 2s

# Switch to DynamoDB tables via the command palette.
Type ":"
Sleep 800ms
Type "dynamo-table"
Sleep 800ms
Enter
Sleep 4s

# Drill into the demo-orders table (first row) to open the query form.
Enter
Sleep 3.5s

# The query form shows PK (orderId) and SK fields.
# Type a PK value to query for.
Type "order-001"
Sleep 800ms

# Run the query.
Enter
Sleep 3s

# The results table shows the matching item(s).
# Open the item JSON detail with `y`.
Type "y"
Sleep 2.5s

# The item detail view shows all attributes as JSON. Close back.
Escape
Sleep 1.5s

# Save the selected item JSON with ctrl+s, typing an explicit /tmp path.
Ctrl+S
Sleep 2s
Ctrl+U
Sleep 300ms
Type "/tmp/saved-dynamo-item.json"
Sleep 800ms
Enter
Sleep 2s

# Create-from-file uses the shared file picker. Select demo-order.json, pause on
# the diff/confirm view, then cancel so the shared demo world is not mutated.
Type "U"
Sleep 2.5s
Enter
Sleep 3s
Escape
Sleep 1.5s

# Back to results. Press esc to return to the query form, then use shift+s to
# show the scan warning and confirm it.
Escape
Sleep 1.5s
Type "S"
Sleep 2s
Enter
Sleep 3s

# Close the DynamoDB viewer overlay.
Escape
Sleep 2s
