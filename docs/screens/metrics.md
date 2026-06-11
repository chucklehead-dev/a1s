# Metrics Pane

Code: `internal/app/metrics` (cluster) + `cmd/a1s/model_metrics.go` /
`cmd/a1s/metrics_host.go` (entry point, facade, adapter).

`overlayMetrics` is a CloudWatch metrics overlay over one resource row: a 2×2
grid of preset sparkline charts (`internal/tui/chart`, render-only) for the
row's catalogued metrics, over a fixed time range. One batched
`cloudwatch:GetMetricData` call loads every chart.

## Keys

- `M` (list screen) opens the pane on the selected row. It is gated by
  `metrics.HasType`: catalogued types open the pane; on an uncatalogued type
  `M` is a no-op with a status note ("no metrics catalogued for <type>"). `M`
  is unbound on the table, so there is no overload to fall through to (unlike
  `l`, which also pans columns).
- `r` refresh (re-anchored window, fresh generation), `[` widen / `]` narrow
  through the range ladder (1h, 3h, 24h, 7d; opens at 1h), `esc` closes.

## Catalog

`internal/app/metrics/catalog.json` (embedded) maps ~10 popular types to up to
four preset metrics each: namespace, metric name, statistic, and the dimension
specs whose values are DERIVED from the row identifier. Most dimensions are the
identifier verbatim (Lambda `FunctionName`, DynamoDB `TableName`, EC2
`InstanceId`, RDS `DBInstanceIdentifier`, Logs `LogGroupName`); the rest carry a
named transform (SQS `QueueName` = the queue URL's last path segment; SNS
`TopicName` = the topic ARN's final segment; ECS `ClusterName`/`ServiceName` =
the service identifier's segments; ALB `LoadBalancer` = the load-balancer ARN's
`app/<name>/<id>` tail). A metric whose dimensions cannot be derived from the
identifier is dropped from the batch (never queried) and reported in the
header.

**S3 verdict**: `AWS::S3::Bucket` is deliberately NOT catalogued. Its storage
metrics (`BucketSizeBytes`, `NumberOfObjects`) are daily-granularity (one point
per day), so a 1h–7d pane would show at most a handful of points and nothing at
the short ranges — too coarse for this surface. Request metrics need an opt-in
metrics configuration that most buckets lack. Dropping S3 keeps the catalog
honest rather than shipping a chart that is almost always empty.

## Ownership

- `metrics.Component` owns pane state, the range/generation state machine, and
  the shared `GetMetricData` keyed limiter (`metrics.Session.MetricLimiter`).
  `metrics.Host` (three methods: `SetStatus`, `SetBusy`,
  `CloseMetricsOverlay`) carries the only app effects; it is compile-asserted
  on `*model`.
- The CloudWatch client resolves app-side through the row's ORIGIN scope
  (`metricsGetterForScope`), so a group-browse row queries through its member
  region, never the group.
- The single batched load is stale-guarded by the pane generation
  (`Pane.Gen`), bumped on open, refresh, range change, and close — the same
  pane-life exception to browse stamps as the event-stream pane.

## Rendering

Charts render through `internal/tui/chart`, a render-only sparkline/grid
wrapper over ntcharts v2 (string output only, no second component model;
deterministic given a fixed series). Cells degrade at narrow widths to the
latest value rather than a corrupted canvas, and always occupy their full grid
cell so the 2×2 layout stays aligned. Contract: `docs/components/chart.md`.

## Boundaries

- Read-only: the pane never mutates resources or scope state.
- One `GetMetricData` call per load — no paging, no follow, no live tail.
- No metric math, no alarms, no Metrics Insights queries.

## Tests

- `internal/app/metrics`: catalog parse + invariants, dimension derivation,
  batched query construction, range/period ladder, series windowing.
- `internal/tui/chart`: golden glyph render, height/width contracts, degrade
  paths.
- `internal/testworld`: `GetMetricData` mock under the smithy gate
  (`mock_metrics_test.go`, real generated cloudwatch client round-trip).
- `cmd/a1s/screen_metrics_test.go`: hotkey gating, overlay routing, stale
  drops, range stepping, uncatalogued no-op, goldens.
- Integration tier: `vt_metrics_test.go` (oracle pattern) drives the pane
  against the demo world and asserts the served series loaded.
