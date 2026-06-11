# SQS Poll Modal

Code: `internal/app/svc/sqs` (cluster) + `cmd/a1s/model_sqs.go` /
`cmd/a1s/sqs_host.go` (entry point, facade, adapter).

`overlaySQSPoll` is the centered modal behind the list-row `p` hotkey on
`AWS::SQS::Queue` rows: fill in a bounded-poll form, receive messages, and
choose to peek (leave in queue) or consume (delete), produce (SendMessage via
`$EDITOR`), or redrive (StartMessageMoveTask on a DLQ).

## Critical Side-Effect: receiveCount Always Increments

**SQS has no side-effect-free peek.** Every call to `ReceiveMessage` starts a
visibility timeout on the returned messages, hiding them from other consumers
until the timeout elapses. Critically, `ApproximateReceiveCount` **increments
for every receive**, even in peek mode. When `receiveCount` exceeds the queue's
`maxReceiveCount`, the message is automatically moved to the DLQ (dead-letter
queue) — without any explicit consume action.

The modal surface prominently warns of this risk in two places:
- After every poll result: status bar note `receiveCount INCREMENTED (DLQ risk)`
- In the results table header: `⚠ receiveCount INCREMENTED — repeated peeking risks DLQ-redrive`

For FIFO queues an additional warning notes: `⚠ FIFO: peeked messages block
their group until timeout elapses`.

## Poll Form (PhaseForm)

The form opens with three fields:

| Field       | Default             | Range      |
|-------------|---------------------|------------|
| messages    | 10                  | 1..10      |
| wait        | 0 (short-poll)      | 0..20 s    |
| visibility  | queue's configured  | 1..43200 s |

The visibility-timeout default is fetched from `sqs:GetQueueAttributes`
immediately on open; the form is pre-filled when the response arrives. This
resolves C-6 from the design: the operator always sees the queue's configured
value and can override it per-poll.

`enter` submits; `tab`/`shift+tab` moves between fields; `esc` closes.
Field text entry suppresses global single-char hotkeys via the registry's
`filterActive`.

## Phases

- **form**: collect parameters (mode, N messages/seconds, visibility)
- **polling**: `sqs:ReceiveMessage` in flight (spinner)
- **results**: message table (MessageId / SentTimestamp / body summary /
  receiveCount); keys:
  - `x` — consume (delete) the selected message (readOnly-gated, confirm)
  - `p` — produce / SendMessage via `$EDITOR` (readOnly-gated)
  - `r` — DLQ redrive / StartMessageMoveTask (readOnly-gated, confirm)
  - `↑`/`↓`/`j`/`k` — select message
  - `esc` — close
- **produce**: `$EDITOR` launched with a scratch file; on editor exit the body
  is read, trimmed, and sent. For FIFO queues the first line must be
  `# GroupID: <id>` (optional `# DedupID: <id>`). An empty body cancels.

## Gates

- `p` only fires on the resource list with `AWS::SQS::Queue` active and a row
  selected; elsewhere it falls through.
- The poll form itself is NOT read-only-gated (`sqs:ReceiveMessage` always
  increments receiveCount regardless). Consume, produce, and redrive are each
  individually read-only-gated inside the modal.
- A missing queue ARN disables redrive (the ARN is inferred from the URL;
  unusual URL formats leave it empty).

## Origin-Scope Discipline

Clients are resolved from the selected row's **origin scope** at open time —
the same scope the row was fetched from. Group-browse rows resolve through
their member `RegionRuntime`; single-region rows resolve through their
`RegionScopeID`. The scope never changes during a poll session.

## FIFO Notes

- Queue is detected as FIFO by `.fifo` URL suffix (from GetQueueAttributes
  on open).
- Peeking FIFO messages blocks the entire message group until the visibility
  timeout elapses; no other consumer for that group can make progress.
- Produce to a FIFO queue requires `MessageGroupId`; `MessageDeduplicationId`
  is optional. The editor template includes prompts for both.
- FIFO dedup prevents repeated sends of the same body in the 5-minute window.

## Staleness

All five async result message types (`AttrsFetchedMsg`, `PollResultMsg`,
`ConsumeResultMsg`, `SendResultMsg`, `RedriveResultMsg`) carry a `Gen` field
that is compared against `PollScreen.Gen` (bumped on every open/close) —
mismatches are silently dropped. The `EditorClosedMsg` is the documented
exception: the path-based match is used because the editor is launched from
inside the modal and the overlay may be closed before the exit fires.

## Ownership

The cluster owns the modal state machine, form validation, all five AWS command
builders, the produce `$EDITOR` round-trip, and the confirm sub-state. `cmd/a1s`
owns the hotkey gate, origin-scope client resolution (four interface types:
Poller, Consumer, Sender, Redriver), QueueURL → ARN inference, and the overlay
enum flip. `sqs.Host` is four methods (`SetStatus`, `SetBusy`,
`CloseSQSOverlay`, `ShowSQSError`), compile-asserted on `*model`.

## Testing

- `internal/app/svc/sqs` package (17 tests, black-box): form → poll lifecycle,
  N-messages / N-seconds bounds, peek semantics, consume confirmation and
  deletion, produce via editor, redrive confirm, gen stale-guard, FIFO body
  extraction, help bindings.
- `internal/testworld/mock_sqs.go` + `mock_sqs_test.go` (14 tests, Smithy
  fidelity gate): real `sqs.Client` round-trips via `httptest.Server`; verifies
  `MD5OfBody` validation, `ReceiveCount` increment, delete exclusion, FIFO
  attributes, `StartMessageMoveTask` task handle, and mock error shaping.
- The integration tier (poll a seeded queue → messages appear → consume deletes
  them) is covered by `TestSQSMockDeleteMessageAndConsume` in the testworld suite
  and the `SQSOracleMessageIDs` oracle test.
