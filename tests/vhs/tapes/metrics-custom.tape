# metrics-custom.tape — custom CloudWatch views opened with `:metrics <name>`.
# A custom view is a free-standing named chart set (metrics.custom in config)
# run against the active REGION scope, independent of any selected row.
#
# Setup (hidden): the shared demo config carries a metrics: section with views:
# but no custom: block, so this tape injects one (a `lambda-health` view, four
# AWS/Lambda charts with literal dimensions) into the generated config.yaml
# before launch. The injection is idempotent — re-running record-all.sh (which
# regenerates the config) re-adds it cleanly. The mock synthesizes GetMetricData
# series for any requested query, so the charts populate.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The demo world's active scope is the
# us-east-1 REGION scope, which custom views require.

Output docs/demo/metrics-custom.gif
Output .tmp/vhs-demo/frames/metrics-custom.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "source tests/vhs/.demo-env.sh"
Enter
Sleep 500ms
# Inject a custom: block under the existing `metrics:` line, once (idempotent).
Type `cfg="$A1S_DEMO_SCENARIO_DIR/config/config.yaml"`
Enter
Type `grep -q '^    custom:' "$cfg" || awk '1;/^metrics:$/{print "    custom:";print "        lambda-health:";print "            namespace: AWS/Lambda";print "            range: 3h";print "            charts:";print "                - label: Invocations";print "                  metric: Invocations";print "                  stat: Sum";print "                  dimensions:";print "                    FunctionName: demo-api";print "                - label: Errors";print "                  metric: Errors";print "                  stat: Sum";print "                  dimensions:";print "                    FunctionName: demo-api";print "                - label: Duration";print "                  metric: Duration";print "                  stat: Average";print "                  dimensions:";print "                    FunctionName: demo-api";print "                - label: Throttles";print "                  metric: Throttles";print "                  stat: Sum";print "                  dimensions:";print "                    FunctionName: demo-api"}' "$cfg" > "$cfg.tmp" && mv "$cfg.tmp" "$cfg"`
Enter
Sleep 500ms
Type "a1s_demo"
Enter
Sleep 5s
Show

# Establish the resource list.
Sleep 2s

# Open the custom metrics view by name via the command palette.
Type ":"
Sleep 800ms
Type "metrics lambda-health"
Sleep 1s
Enter
Sleep 5s

# Widen the time range to see more history.
Type "["
Sleep 3s

# Close the metrics pane.
Escape
Sleep 2s
