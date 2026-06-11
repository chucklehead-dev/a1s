# Kinesis Shard Tailer

Code: `internal/awsclient/kinesis.go` (narrow interfaces + SDK adapter),
`internal/app/svc/kinesis` (shard table component), `cmd/a1s/aws_kinesis.go`
(lazy client accessor), `cmd/a1s/kinesis_host.go` (adapter + overlay wiring),
`cmd/a1s/kinesis_produce.go` (produce flow), `cmd/a1s/model_kinesis.go`
(entry points), `internal/app/streams/source_kinesis.go` (Source adapter).

Two overlay surfaces serve the Kinesis tailer:

- **`overlayKinesisShards`** — the shard table: lists open shards for the
  selected `AWS::Kinesis::Stream`, allows marking shards for tailing, and
  lets the operator choose an iterator type before starting.
- **`overlayEventStream`** — the shared event-stream pane (re-used) with
  `KindKinesis`: renders records as `Timestamp | Partition Key | Body summary`;
  supports follow-by-poll, peek, `d` (decode), and `p` (produce).

## Entry Point

`enter` on an `AWS::Kinesis::Stream` row opens the shard table. The action is
registered as a `ServiceAction` in `cmd/a1s/model_service_actions.go`
(append-only pattern; no new global-key case added).

## Shard Table Overlay (`overlayKinesisShards`)

Keys while the shard table is open:

| Key | Action |
|-----|--------|
| `space` | Toggle shard mark |
| `enter` | Start tail on marked shards (falls back to cursor shard if none marked) |
| `L` | Set iterator type to LATEST (default) |
| `t` | Set iterator type to TRIM_HORIZON |
| `↑`/`↓` | Move cursor |
| `esc` | Close shard table |

The shard table resolves the Kinesis client from the selected row's origin
scope at open time (origin-scope discipline). `kinesisShardAdapter` in
`kinesis_host.go` binds the `svckinesis.Component` onto `screenController`.

## Stream Pane (`overlayEventStream` with `KindKinesis`)

When `StartShardTail` fires (`enter` from the shard table), `startKinesisTail`
in `kinesis_host.go` creates a `*streams.KinesisSource` over the marked shards
and calls `m.openEventStream(streams.KindKinesis, src, streamName)`, which flips
to `overlayEventStream` and starts the first poll.

**C-7 seam finding (reported):** `KinesisSource` is stateful (`*KinesisSource`
pointer receiver). The `streams.Source` interface is time-window-based
(`Fetch(ctx, window, cursor)`); Kinesis uses iterator-based positioning. The
source carries per-shard iterators internally in `nextIters map[string]string`,
ignores the `Window` parameter, and returns a nil cursor so the pane does not
chain pages. Follow-by-poll re-arms naturally via `FollowTick`. No modification
to the `Source` interface was needed.

Keys in the Kinesis stream pane:

| Key | Action |
|-----|--------|
| `enter` | Peek: opens the record body in the viewport (JSON → YAML via props; plaintext as-is) |
| `d` | Decode: alias for peek (same JSON/plaintext rendering via `peekContent`) |
| `p` | Produce: open `$EDITOR`, write record body; then enter a partition key; call `PutRecord`. Gated by read-only. |
| `f` | Toggle follow (follow-by-poll at 2s–30s backoff; snaps back on new records) |
| `r` | Refresh (re-seed iterators on next Fetch) |
| `esc` | Step: peek → table → close pane |

**Follow mode** starts immediately when the pane opens (`KindKinesis` sets
`Pane.Follow = true` in `OpenPane`), polling all shards at the configured
backoff schedule.

## Produce Flow (`p` key, `cmd/a1s/kinesis_produce.go`)

1. **Editor phase**: `$EDITOR` opens a temp file (`a1s-kinesis-produce-*.yaml`)
   with a comment header. The operator writes the record body and saves.
2. **Prompt phase**: an inline partition-key prompt (standard `tuiprompt.Model`)
   captures the key. `enter` confirms; `esc` cancels.
3. **Put phase**: `PutRecord` is called with a 30-second context. Success or
   failure surfaces as a status note.

Read-only gating: `m.readOnlyGate()` blocks `openKinesisProduce` before the
editor opens, surfacing `"⚠ read-only mode"` in the status bar. The
`kinesisProduceFocused()` predicate suppresses global single-char keys while
the partition-key prompt owns text entry.

## AWS Client

`internal/awsclient/kinesis.go` defines four narrow interfaces:

- `KinesisShardLister` — `ListShards`
- `KinesisIteratorGetter` — `GetShardIterator`
- `KinesisRecordReader` — `GetRecords`
- `KinesisProducer` — `PutRecord`

`KinesisClient` combines all four. `KinesisAdapter` wraps `*kinesis.Client` from
`aws-sdk-go-v2/service/kinesis`. The lazy accessor in `cmd/a1s/aws_kinesis.go`
follows the same pattern as `ccClient`, `lambdaClient`, etc.

## Mock

`internal/testworld/mock_kinesis.go` implements the four operations:

- **ListShards**: filters by `StreamName` from the world's `KinesisShards` fixtures.
- **GetShardIterator**: encodes position as `"<shardID>@<offset>"` tokens; LATEST
  starts at the fixture count; TRIM_HORIZON starts at 0.
- **GetRecords**: decodes the token, slices records from `KinesisRecords`
  fixtures, advances the token, returns the page.
- **PutRecord**: deterministic SequenceNumber derived from `fnv32(partitionKey)`.

Smithy-fidelity gate: `internal/testworld/mock_kinesis_test.go` drives the
real `aws-sdk-go-v2/service/kinesis` client against the mock server to prove
wire shapes, base64 Data blobs, epoch-seconds timestamps, and pagination
advance correctly.

## Tests

- `internal/testworld/mock_kinesis_test.go`: Smithy fidelity gate (ListShards,
  GetShardIterator × TRIM_HORIZON + LATEST, GetRecords paged, PutRecord
  determinism). Four tests, all passing.
- `internal/app/svc/kinesis/kinesis_test.go`: unit tests for the shard table
  component (mark toggle, cursor clamp, MarkedShardIDs fallback, stale-guard
  on ShardsMsg, error surface, ActivityText). Seven tests.
- `internal/app/streams/source_kinesis_test.go`: KinesisSource Fetch seeding,
  iterator advancement, error propagation, CanFollow, summary truncation.

## Ownership

- `svckinesis.Host` (three methods: `SetStatus`, `SetBusy`, `CloseKinesisOverlay`)
  is compile-asserted on `*model`.
- No enhanced fan-out; polling only.
- No window-based load (KindKinesis ignores the time Window; follow-by-poll
  is the only data-delivery path once the pane opens).
