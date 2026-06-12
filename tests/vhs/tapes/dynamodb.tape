# dynamodb.tape — DynamoDB query-first viewer: switch to DynamoDB tables via
# the command palette, drill into a table (enter) to open the query form,
# run a PK query (order-001), view the results, and open item JSON detail (y).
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

# Back to results. Press esc to return to the query form.
Escape
Sleep 1.5s

# Close the DynamoDB viewer overlay.
Escape
Sleep 2s
