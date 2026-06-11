# Step Functions Executions

Code: `internal/awsclient/sfn.go` (narrow interfaces + SDK adapter),
`internal/app/svc/sfn` (SFN component), `cmd/a1s/aws_sfn.go`
(lazy client accessor), `cmd/a1s/sfn_host.go` (adapter + overlay wiring),
`cmd/a1s/model_sfn.go` (start-execution flow), `internal/app/streams/source_sfn.go`
(Source adapter).

One overlay surface serves the SFN feature:

- **`overlayEventStream`** — the shared event-stream pane (re-used) with
  `KindSFN`: renders executions as `StartDate | Status | Name`; supports
  follow-by-poll and `p` (start-execution).

## Entry Point

`enter` on an `AWS::StepFunctions::StateMachine` row opens the executions
stream pane directly. The action is registered as a `ServiceAction` in
`cmd/a1s/model_service_actions.go` (append-only pattern; no new global-key
case added). Unlike Kinesis, there is no intermediate overlay — executions
load straight into `overlayEventStream`.

## Stream Pane (`overlayEventStream` with `KindSFN`)

When `openSFNExecutions` fires, it creates an `*streams.SFNSource` over the
state machine ARN and calls `m.openEventStream(streams.KindSFN, src, name)`,
which flips to `overlayEventStream` and starts the first poll.

The `SFNSource` calls `ListExecutions` on every `Fetch`. Like `KinesisSource`,
it ignores the `Window` parameter (executions are not time-window-based), returns
a nil cursor, and relies on `CanFollow() = true` for follow-by-poll.

Keys in the SFN stream pane:

| Key | Action |
|-----|--------|
| `enter` | Peek: opens `DescribeExecution` detail (input/output/error JSON) in the viewport |
| `p` | Start-execution: open `$EDITOR`, write input JSON; call `StartExecution`. Gated by read-only. |
| `f` | Toggle follow (follow-by-poll at 2s–30s backoff) |
| `r` | Refresh |
| `esc` | Step: peek → table → close pane |

**Follow mode** starts immediately when the pane opens (`KindSFN` sets
`Pane.Follow = true` in `OpenPane`), polling the state machine's execution list.

## Start-Execution Flow (`p` key, `cmd/a1s/model_sfn.go`)

1. **Editor phase**: `$EDITOR` opens a temp file (`a1s-sfn-start-*.json`) with
   a JSON comment header. The operator writes the input JSON and saves. JSON
   comments (`// ...`) are stripped before submission.
2. **Submit phase**: `StartExecution` is called with a generated execution name
   (`a1s-<timestamp>`) and the stripped JSON input. A 30-second context governs
   the call.
3. **Result phase**: Success surfaces the execution ARN in the status bar; failure
   surfaces the error message.

Read-only gating: `m.readOnlyGate()` blocks `openSFNStart` before the editor
opens, surfacing `"⚠ read-only mode"` in the status bar.

The `p` key is intercepted in `streamsPaneAdapter.update` in `streams_host.go`,
parallel to the Kinesis produce case, gated by `pane.Kind == streams.KindSFN`.

## Execution Detail (peek)

`enter` on an execution row calls `DescribeExecution` and renders the result
through the existing props/peek viewport. The detail includes:

- `input` — the JSON input passed at start time
- `output` — the JSON output (if succeeded)
- `error` / `cause` — the failure reason (if failed)

## AWS Client

`internal/awsclient/sfn.go` defines three narrow interfaces:

- `SFNExecutionLister` — `ListExecutions`
- `SFNExecutionDescriber` — `DescribeExecution`
- `SFNExecutionStarter` — `StartExecution`

`SFNClient` combines all three. `SFNAdapter` wraps `*sfn.Client` from
`aws-sdk-go-v2/service/sfn`. The lazy accessor in `cmd/a1s/aws_sfn.go`
follows the same pattern as `kinesisClient`, `lambdaClient`, etc.

**Signing name note**: The SFN SDK uses `states` as its signing name (not
`sfn`). The mock server routes on this signing name; all SFN requests arrive
with `X-Amz-Target: AmazonStates.*`.

## Mock

`internal/testworld/mock_sfn.go` implements the three operations under the
`states` service name:

- **ListExecutions**: filters by `stateMachineArn` from the world's
  `SFNExecutions` fixtures.
- **DescribeExecution**: looks up by `executionArn`; returns full detail
  including input/output/error/cause.
- **StartExecution**: validates the input JSON, generates a deterministic
  execution ARN from the state machine ARN and name, and stores the new
  execution with `RUNNING` status.

Smithy-fidelity gate: `internal/testworld/mock_sfn_test.go` drives the real
`aws-sdk-go-v2/service/sfn` client against the mock server to prove wire
shapes (ISO-8601 timestamps, ARN format, status enum values) correctly.

## Tests

- `internal/testworld/mock_sfn_test.go`: Smithy fidelity gate
  (ListExecutions, DescribeExecution, StartExecution). Three tests, all passing.
- `internal/app/svc/sfn/sfn_test.go`: unit tests for the SFN component
  (New, ApplyStyles, ListExecutions loader, StartExecution loader,
  DescribeExecution loader, error surfaces). Six tests.
- `internal/app/streams/source_sfn.go`: SFNSource Fetch + CanFollow.

## Allium Spec

The `-- ==== Step Functions ====` section in `specs/a1s.allium` covers:

- **Externals**: `SFN`, `StateMachine`
- **Enum**: `SFNExecutionStatus` (running, succeeded, failed, timed_out, aborted)
- **Values**: `SFNExecutionSummary`, `SFNExecutionDetail`
- **Contract**: `SFNApi` (list_executions, describe_execution, start_execution)
- **Entity**: `SFNStartRequest` with confirming→in_progress→succeeded/failed state machine
- **Rules**: OpenSFNExecutions, SFNExecutionsFetched, OpenSFNExecutionDetail,
  BeginSFNStartExecution, SFNStartExecutionSubmitted, SFNStartExecutionSucceeded,
  SFNStartExecutionFailed
- **Invariants**: SFNStartRequestsRespectReadOnly, SFNStartRequestsHaveInput
- **Surfaces**: StateMachineRow, SFNExecutionsSurface, SFNIntegration

`allium check` produces 0 errors (all SFN diagnostics are warnings/info,
matching the established async-modeling pattern used by DynamoDB, SQS, and S3).

## Ownership

- `svcsfn.Host` (three methods: `SetStatus`, `SetBusy`, `ShowSFNError`) is
  compile-asserted on `*model`.
- `streams.KindSFN` extends the `Kind` iota in `internal/app/streams/events.go`.
- `SFNSource.CanFollow() = true`; polling-only delivery (no window-based load).
