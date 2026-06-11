# SNS Publish Modal

Code: `internal/app/svc/sns` (cluster) + `cmd/a1s/model_sns.go` /
`cmd/a1s/sns_host.go` (entry point, facade, adapter).

`overlaySNSPublish` is the centered modal behind the list-row `p` hotkey on
`AWS::SNS::Topic` rows: fill in a parameter form (optional Subject; FIFO
fields for FIFO topics), write the message body in `$EDITOR`, confirm against
the topic ARN + byte size + subscriber count, and call `sns:Publish`. The
resulting `MessageId` appears in the status bar.

## Phases

| Phase | Description |
|-------|-------------|
| **form** | Collect optional Subject; for FIFO topics, required MessageGroupId and optional MessageDeduplicationId |
| **editor** | `$EDITOR` open for the message body; empty body cancels |
| **confirm** | Shows topic ARN, body byte size, and approximate subscriber count; `y`/enter submits, `n`/esc cancels |
| **publish** | `sns:Publish` in flight (spinner) |
| **result** | Publish succeeded — shows the assigned MessageId |
| **failed** | AWS-level error — shows the error text; `esc`/enter closes |

## Parameter Form (PhaseForm)

Standard topics expose one field:

| Field   | Required | Notes                      |
|---------|----------|----------------------------|
| Subject | No       | Optional message subject   |

FIFO topics (ARN suffix `.fifo`) add two additional fields:

| Field                  | Required | Notes                          |
|------------------------|----------|--------------------------------|
| MessageGroupId         | **Yes**  | Required to preserve ordering  |
| MessageDeduplicationId | No       | Optional; 5-minute dedup window|

Validation fires on `enter`: a missing `MessageGroupId` for a FIFO topic shows
an inline error and keeps the form open. `tab`/`shift+tab` moves between fields;
`esc` closes.

## Message Body Editor

After the form passes validation, `$EDITOR` opens with a temp file named
`a1s-sns-publish-*.txt`. Saving and closing the editor with a non-empty body
advances to the confirm step. An empty (all-whitespace) body silently cancels
the session.

Stale editor-close events (path mismatch) are dropped — the documented
exception to the Gen-based stale guard (see Staleness below).

## Confirm Step (PhaseConfirm)

Shows:

- Topic ARN
- Body byte count
- Subject (if provided)
- MessageGroupId (if FIFO)
- Approximate subscriber count from `sns:GetTopicAttributes` (shown as
  "fetching…" until resolved; a fetch error shows nothing rather than
  blocking the confirm)

Keys: `y`/enter = publish, `n`/esc = cancel.

## FIFO Detection

A topic is treated as FIFO if its ARN ends in `.fifo` (lowercase). The check
uses `strings.HasSuffix(topicARN, ".fifo")` — the ARN is the CloudControl
identifier and is always lowercase. FIFO detection governs whether the form
shows the MessageGroupId and MessageDeduplicationId fields.

## Gates

- `p` only fires on the resource list with `AWS::SNS::Topic` active and a row
  selected; elsewhere `p` falls through to other overloads.
- Publish is **read-only-gated**: `sns:Publish` mutates the topic, so the
  action is blocked in read-only mode (the `ReadOnly: true` flag on the
  `ServiceAction` entry).
- A missing session or empty row selection prevents the action from opening.

## Origin-Scope Discipline

Both clients (`SNSPublisher`, `SNSTopicAttributer`) are resolved from the
selected row's **origin scope** at open time — the same scope the row was
fetched from. Group-browse rows resolve through their member `RegionRuntime`;
single-region rows resolve through their `RegionScopeID`. The scope never
changes during a publish session.

## Staleness

- `PublishResultMsg` and `AttrsFetchedMsg` carry a `Gen` field compared against
  `PublishScreen.Gen` (bumped on every `OpenPublish`/`ClosePublish`) — mismatches
  are silently dropped.
- `EditorClosedMsg` is matched by **path** (the documented exception): the temp
  file path is compared; a mismatch is dropped. This handles the case where the
  overlay closes before the `tea.ExecProcess` exit fires.

## Ownership

The cluster owns the modal state machine, form validation, the editor
round-trip, the async `FetchAttrsCmd` / `PublishCmd` builders, and the confirm
sub-state. `cmd/a1s` owns the hotkey gate, origin-scope client resolution,
FIFO detection at open time, and the overlay enum flip. `sns.Host` is four
methods (`SetStatus`, `SetBusy`, `CloseSNSOverlay`, `ShowSNSError`),
compile-asserted on `*model`.

## Testing

- `internal/app/svc/sns` package (11 tests, black-box): full publish flow,
  FIFO group-id requirement, stale result/attr/editor-close guards, AWS error
  parking on PhaseFailed, empty-body cancel, confirm cancel, temp file cleanup.
- `internal/testworld/mock_sns.go` + `mock_sns_test.go` (7 tests, Smithy
  fidelity gate): real `sns.Client` round-trips via `httptest.Server`; verifies
  `GetTopicAttributes` attribute parsing, `Publish` MessageId shape, FIFO
  group-id requirement, topic-not-found error shaping, and mock error injection.
