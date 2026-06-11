# Post-release backlog (v1.1 candidates)

Maintainer-approved queue, ordered. Each item names its prerequisite machinery
(all landing in v1), so these are consumers, not redesigns.

1. **Bulk tag editor** — mark rows → `T` → modal form (add/change/remove a
   tag) → batched `UpdateResource` RFC 6902 patches through the existing
   confirm/progress flow. Consumes: marks, mutation machinery, tag columns
   (makes them round-trip). More differentiating than charts; do first.
2. **IAM policy pretty-printing in detail view** — detect URL-encoded/minified
   policy documents in resource properties and render indented JSON in the
   YAML view. Tiny QoL, outsized feel.
3. **Metrics pane** — `M` on a row: 2×2 preset chart grid (sparkline/line)
   via ntcharts **v2 branch** (`github.com/NimbleMarkets/ntcharts/v2`, plain
   string rendering only — no second component model; thin app-effect-free
   wrapper in `internal/tui/chart`). Data: one batched
   `cloudwatch:GetMetricData` per pane through `internal/awsclient` +
   fetch-pool rate keys + stale guards. Needs a curated embedded
   type→metrics/dimension catalog (~10 popular types; precedent: the
   relationship-refs catalog). Mock: `GetMetricData` under the smithy gate
   with deterministic world series → golden-testable charts.
4. **Row-staleness matcher** — consume the scope watch's `WatchEventsMsg`
   (typed `Resources[]` already on `StreamEvent`), intersect with loaded row
   identifiers, mark/refresh hits. The principled auto-refresh.
5. **CloudWatch Alarms as a stream source** — alarm state transitions through
   the existing stream-source interface; ALARM-count status badge beside the
   watch badge.
6. **CloudFormation stack events as a stream source** —
   `DescribeStackEvents` on `AWS::CloudFormation::Stack` rows; third source,
   zero pane changes; IaC users' native change history.
7. **CloudWatch Logs Insights** — `StartQuery`/`GetQueryResults` with a query
   input UX and per-GB cost guardrails. Deliberately deferred: v1's
   server-side `filterPattern` + in-pane search covers grep-shaped needs.
8. **Move `account:ListRegions` into the Go testworld mock** — replaces the
   `tests/vhs/account-mock.js` node sidecar.
9. **Copy-identifier row action** — first explicit row action (the
   architecture docs' "no action menu" stance assumes explicit actions exist).
10. **File the upstream Bombadil resize-race issue** — draft ready at
   `docs/testing/bombadil/upstream-resize-race.md`.
11. **Deep CloudTrail history (trail/Lake discovery)** — opt-in stream source
   behind `DescribeTrails`; v1 uses the free 90-day event history only.
12. **Type-picker stale palette text** — cosmetic wart found during demo
   recording: the picker opened by scope activation inherits prior input.
