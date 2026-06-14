# DynamoDB Table Viewer

Code: `internal/app/svc/dynamodb` (cluster) + `cmd/a1s/dynamodb_host.go`
(Host adapter, compile-asserted `var _ svcdynamo.Host = (*model)(nil)`) +
`cmd/a1s/aws_dynamodb.go` (lazy DynamoDB client accessor).

The DynamoDB viewer is a **query-first** table viewer and item editor that
opens when the operator presses `enter` on an `AWS::DynamoDB::Table` row in
the resource list. It is a full-screen overlay (`overlayDynamo`,
`overlayRenderFullBody`) registered in the overlay registry.

## Phase state machine

```
PhaseLoadingSchema  → (DescribeTable completes) → PhaseQueryForm
PhaseQueryForm      → (enter / run query)       → PhaseResults
                    → (shift+s / scan)           → PhaseScanWarning
PhaseScanWarning    → (y / enter confirm)        → PhaseResults
                    → (n / esc cancel)           → PhaseQueryForm
PhaseResults        → (y)                        → PhaseItemDetail
                    → (e, read-only gated)       → PhaseEditing
                    → (+, read-only gated)       → PhaseEditing
                    → (ctrl+s)                   → PhaseSavePath
                    → (U, read-only gated)       → file picker → PhaseConfirmWrite
                    → (esc)                      → PhaseQueryForm
PhaseItemDetail     → (esc)                      → PhaseResults
PhaseEditing        → (editor closes / save)     → PhaseConfirmWrite
                    → (editor closes / empty)    → PhaseResults (cancelled)
PhaseConfirmWrite   → (y / enter)                → PhaseWriting
                    → (n / esc)                  → PhaseResults
PhaseWriting        → (PutItem response)         → PhaseResults (refresh)
```

## Query-first UX

`DescribeTable` resolves the key schema (PK name/type + optional SK + GSIs)
before the form opens. The schema is cached in `Session.SchemaCache` so
switching back to the same table skips the round-trip.

The **query form** shows:
- PK value (required; validation rejects empty)
- SK condition (operator + value; "between" takes a second value)
- Index selector (base table or any GSI by name)

Submitting issues a `Query` with a `KeyConditionExpression`. The stale-guard
`Gen` and `QueryID` fields prevent a stale async response from clobbering a
newer query.

**Scan** is the explicit fallback: `shift+s` on the query form shows a cost
warning. Confirming (`y`) issues a `Scan` with `Limit: 100` (1-page cap per
design). Load-more (`m`) fetches the next page. Scan results use a separate
stale guard (`ScanID`).

## Columns

PK and SK are pinned first. Remaining attribute names from all loaded items
are collected and sorted alphabetically. The column set updates after each
page load.

## Item detail

`y` on a results row opens the item's JSON as a full-screen detail view
(`PhaseItemDetail`). `esc` closes back to results.

## Edit / Create (mutate pattern)

`e` opens the selected item for editing in `$EDITOR`; `+` opens a new blank
skeleton from the key schema. Both use `editbuf.WriteTempFile` and
`tea.ExecProcess` (via `svcdynamo.EditorCmd`). On save:

1. Comment lines (lines starting `#`) are stripped.
2. The body is JSON-validated; errors are annotated back into the file and
   the editor reopens.
3. A diff is shown in `PhaseConfirmWrite` (before vs. after for edit; empty
   before for create).
4. Confirming issues `PutItem`. The stale guard (`Gen`, `OpID`) prevents a
   stale response from applying.
5. On success, the results refresh automatically (re-query or re-scan).

Both paths are gated by `not config.read_only`.

## AWS client

`internal/awsclient/dynamodb.go` defines `DynamoClient` (interface) and
`DynamoSDKAdapter` (wrapper around `*dynamodb.Client`). The lazy accessor
in `cmd/a1s/aws_dynamodb.go` builds the client from the row's origin scope
credentials (origin-scope discipline: never the active browser scope).

## Keys

| Key | Phase | Action |
|-----|-------|--------|
| `enter` | resource list (`AWS::DynamoDB::Table`) | open viewer |
| `tab` | PhaseQueryForm | cycle field focus |
| `enter` | PhaseQueryForm | run query |
| `shift+s` | PhaseQueryForm | show scan warning |
| `y` / `enter` | PhaseScanWarning | confirm scan |
| `n` / `esc` | PhaseScanWarning | cancel scan |
| `↑` / `k` | PhaseResults | cursor up |
| `↓` / `j` | PhaseResults | cursor down |
| `y` | PhaseResults | item JSON detail |
| `e` | PhaseResults | edit item in $EDITOR |
| `+` | PhaseResults | create new item |
| `ctrl+s` | PhaseResults | save selected item JSON to a file |
| `U` | PhaseResults | create item from a picked JSON file |
| `m` | PhaseResults (HasMore) | load next page |
| `enter` | PhaseSavePath | save item JSON |
| `esc` | PhaseResults | back to query form |
| `esc` | PhaseSavePath | cancel save |
| `esc` | PhaseItemDetail | back to results |
| `y` / `enter` | PhaseConfirmWrite | confirm PutItem |
| `n` / `esc` | PhaseConfirmWrite | cancel write |
| `esc` | any | close overlay |

## Ownership

- `internal/app/svc/dynamodb/` — cluster package (Host, Session, Component,
  Messages, View, Commands)
- `internal/awsclient/dynamodb.go` — client interface + SDK adapter
- `cmd/a1s/aws_dynamodb.go` — lazy client accessor
- `cmd/a1s/dynamodb_host.go` — compile-asserted Host + `dynamoAdapter`
  screenController
- `cmd/a1s/model.go` — `overlayDynamo` enum value + `dynamoViewer` field
- `cmd/a1s/model_update.go` — message routing for SchemaReady, QueryPage,
  ScanPage, PutItemResult, EditorClosed
- `cmd/a1s/model_service_actions.go` — `enter` on `AWS::DynamoDB::Table`
  service action entry
- `cmd/a1s/registry.go` — `overlayDynamo` registry entry

## Test coverage

- `internal/testworld/mock_dynamodb.go` — mock server operations (Smithy
  fidelity round-trips in `mock_dynamodb_test.go`)
- `internal/app/svc/dynamodb/component_test.go` — 23 unit tests covering
  schema derivation, column ordering, SK conditions, scan warning phase,
  cost cap, stale guards, GSI selection, item detail, AttrJSON round-trip,
  and cursor boundary behavior
