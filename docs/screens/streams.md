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

## Fast-follow hook

`streams.StreamEvent` carries CloudTrail's `Resources[]` as a typed field
(`EventResource`), and the scope change watch delivers `WatchEventsMsg`
(events + scope ref + region), so a row matcher consuming `WatchEventsMsg`
to mark stale rows is a small follow-up, not a redesign.

## Tests

- `internal/app/streams`: source paging/window/rate tests against the
  testworld mock through real SDK clients; merge/dedupe, window math, and
  follow-backoff laws.
- `cmd/a1s/screen_streams_test.go`: hotkey gating, overlay routing, stale
  drops, follow/tail lifecycle, filter entry, goldens.
- Integration tier: `vt_streams_test.go` (oracle pattern) drives the logs
  pane against a demo world.
