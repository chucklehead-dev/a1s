# Event Stream Pane

Code: `internal/app/streams` (cluster) + `cmd/a1s/model_streams.go` /
`cmd/a1s/streams_host.go` (entry points, facade, adapter).

`overlayEventStream` is the k9s-logs-style pane over one event source: a
time-ordered table (`Timestamp | Actor | Summary`; log rows have no actor
column) with an in-pane detail peek. One pane serves two sources behind the
`streams.Source` seam (`Fetch(window, cursor)` + `CanFollow`):

- **CloudWatch Logs** (`l` on a resource-list row, log-capable types only):
  `FilterLogEvents` over bounded windows with an optional server-side filter
  pattern. Follow mode (`f`) prefers a `StartLiveTail` push stream and falls
  back to repeated forward polls with backoff (2s doubling to 30s, snapping
  back on news) when the tail transport is unwired or fails — the fallback is
  also the SDK-mock test path, since the mock does not model the streaming
  protocol; live tail itself is live-tier/manual coverage.
- **CloudTrail event history** (`H` on any resource-list row): `LookupEvents`
  with the row identifier as the `ResourceName` attribute. Poll-only (event
  history lags minutes behind); manual refresh and bounded windows. Every
  `LookupEvents` call waits on the shared 2 TPS `fetch.KeyedLimiter` bucket
  for its credential+region (`streams.Session.TrailLimiter` is the single
  pacing source).

## Keys

- `l` / `H` (list screen) open the pane. `l` is gated by
  `streams.LogGroupForType`: `AWS::Logs::LogGroup` rows stream their own
  group, `AWS::Lambda::Function` rows stream `/aws/lambda/<name>`. On those
  two types `l` no longer pans the table right (right-arrow still pans); on
  every other type `l` falls through to the pan.
- `r` refresh (re-anchored window, fresh generation), `[` widen / `]` narrow
  through the preset ladder (15m, 1h, 6h, 1d, 7d; logs open at 1h, history
  at 1d), `f` follow (logs only), `/` server-side filter (logs only; enter
  commits + reloads, esc cancels keeping the committed pattern).
- `enter` peeks the selected event's raw document (CloudTrailEvent JSON or
  the full log message) rendered through the detail/YAML machinery; `esc`
  steps peek → table → closed.

## Ownership

- `streams.Component` owns pane state, the mode/window/follow state machine,
  and the shared trail limiter. `streams.Host` (three methods: `SetStatus`,
  `SetBusy`, `CloseStreamOverlay`) carries the only app effects; it is
  compile-asserted on `*model`.
- Source clients resolve app-side through the row's ORIGIN scope
  (`logEventsListerForScope` etc.), so a group-browse row streams through its
  member region, never the group.
- Async results are stale-guarded by the pane generation (`Pane.Gen`),
  bumped on open, refresh, range/filter change, and close — the documented
  exception family to browse stamps: pane results are a function of the pane
  life, not the browse target. Live tail sessions are closed on follow-off,
  refresh, close, and stale arrival, so the stream and its pump goroutine
  never outlive their consumer.

## Boundaries

- Read-only: the pane never mutates resources or scope state.
- No EventBridge, no trail discovery (`DescribeTrails`), and no CloudWatch
  Logs Insights (`StartQuery`) — Insights is explicitly deferred.
- The mock's `filterPattern` support is plain substring matching, a
  documented divergence from the full CloudWatch pattern syntax.

## Scope change watch (badge-only v1)

While a target is active, `streams.Watch` polls every member region's
CloudTrail event history scope-wide on a jittered 60–120s cadence (one
`LookupEvents` page per region per cycle, paced through the shared 2 TPS
limiter; event history is free — worst case ~1–2 calls/min/region). Each
region keeps a high-water-mark cursor seeded at activation (no history
back-fill), retaining the boundary second's event ids so the inclusive
re-read cannot recount. New management events raise a status badge
("● N changes") in the shell activity slot (live loading text wins the
slot). The `:changes` built-in command opens this same pane scope-wide —
a `CompositeSource` merges group member regions through one cursor — and
clears the badge.

Lifecycle: the watch arms in `activateTarget`/`activateTargetForTypeSelection`
(`startScopeWatch`); a re-activation of the SAME scope (resource-type
switch) keeps cursors and badge; a different scope or
`clearActiveContextAfterDelete` resets generation, cursors, and badge.
Results are stale-guarded by the watch generation; poll errors are silent
(the next cycle retries). NO row marking and NO targeted refresh in v1.

## Fast-follow hook

`streams.StreamEvent` carries CloudTrail's `Resources[]` as a typed field
(`EventResource`), and the watch delivers `streams.WatchEventsMsg` (typed
events + scope key + member region scope id + region) through the root
dispatch, so a row matcher consuming `WatchEventsMsg` to mark stale loaded
rows is a small follow-up, not a redesign — the consumption point is the
`streams.WatchEventsMsg` case in `model_update.go`.

## Tests

- `internal/app/streams`: source paging/window/rate tests against the
  testworld mock through real SDK clients; merge/dedupe, window math,
  follow-backoff laws; watch cursor/badge/fan-out with injected clock and
  jitter (never wall-clock sleeps); composite-cursor sequencing.
- `cmd/a1s/screen_streams_test.go` + `cmd/a1s/watch_test.go`: hotkey gating,
  overlay routing, stale drops, follow/tail lifecycle, filter entry, badge
  rendering, `:changes`, scope-switch/teardown resets, goldens.
- Integration tier: `vt_streams_test.go` (oracle pattern) drives the logs
  pane against a demo world.
