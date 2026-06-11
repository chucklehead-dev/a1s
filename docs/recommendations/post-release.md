# Post-release backlog (v1.1 candidates)

Maintainer-approved queue, ordered. Each item names its prerequisite machinery
(all landing in v1), so these are consumers, not redesigns.

1. **Metrics pane** — `M` on a row: 2×2 preset chart grid (sparkline/line)
   via ntcharts **v2 branch** (`github.com/NimbleMarkets/ntcharts/v2`, plain
   string rendering only — no second component model; thin app-effect-free
   wrapper in `internal/tui/chart`). Data: one batched
   `cloudwatch:GetMetricData` per pane through `internal/awsclient` +
   fetch-pool rate keys + stale guards. Needs a curated embedded
   type→metrics/dimension catalog (~10 popular types; precedent: the
   relationship-refs catalog). Mock: `GetMetricData` under the smithy gate
   with deterministic world series → golden-testable charts.
2. **Row-staleness matcher** — consume the scope watch's `WatchEventsMsg`
   (typed `Resources[]` already on `StreamEvent`), intersect with loaded row
   identifiers, mark/refresh hits. The principled auto-refresh.
3. **CloudWatch Alarms as a stream source** — alarm state transitions through
   the existing stream-source interface; ALARM-count status badge beside the
   watch badge.
4. **CloudWatch Logs Insights** — `StartQuery`/`GetQueryResults` with a query
   input UX and per-GB cost guardrails. Deliberately deferred: v1's
   server-side `filterPattern` + in-pane search covers grep-shaped needs.
5. **Move `account:ListRegions` into the Go testworld mock** — replaces the
   `tests/vhs/account-mock.js` node sidecar.
6. **Copy-identifier row action** — first explicit row action (the
   architecture docs' "no action menu" stance assumes explicit actions exist).
7. **File the upstream Bombadil resize-race issue** — draft ready at
   `docs/testing/bombadil/upstream-resize-race.md`.
8. **Deep CloudTrail history (trail/Lake discovery)** — opt-in stream source
   behind `DescribeTrails`; v1 uses the free 90-day event history only.
9. **Type-picker stale palette text** — cosmetic wart found during demo
   recording: the picker opened by scope activation inherits prior input.
