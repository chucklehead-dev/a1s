# Secrets Manager Reveal Modal

Code: `internal/app/svc/secrets` (cluster) + `cmd/a1s/model_secrets.go` /
`cmd/a1s/secrets_host.go` (entry point, facade, adapter).

`overlaySecretsReveal` is the centered modal behind the `enter` hotkey on
`AWS::SecretsManager::Secret` rows: confirm intent, fetch the secret value via
`GetSecretValue`, and display it masked-by-default in the terminal. The value
is held in memory only for the open view and is zeroed on close.

## Security Invariants (non-negotiable)

- The secret value is **never logged** — not at debug level, not in any
  structured log field.
- The secret value is **never written to disk or cache** — it passes through
  memory only.
- The secret value is **never present in golden files** — tests assert on
  structure and masking state only, never on real or fake secret content.
- `SecretBinary` payloads are discarded at the `awsclient` adapter layer; only
  the byte length reaches the UI. The raw bytes are never surfaced.
- On close (`CloseReveal`), the value field is zeroed and the generation counter
  is bumped. Any in-flight fetch result carrying the old generation is silently
  dropped on arrival.

## Phases

- **confirming**: "reveal secret value? it will display in the terminal" — `y`
  advances to fetching; `n` or `esc` closes.
- **fetching**: `secretsmanager:GetSecretValue` in flight (spinner). `esc`
  closes immediately; a stale result that arrives after close is dropped.
- **displaying**: value rendered in the terminal. Keys:
  - `r` — toggle mask (bullets ↔ value)
  - `esc` — close and zero the value

## Masking

The value is **masked by default** when the display phase opens — bullets
(`••••`) are shown. Pressing `r` toggles between masked and revealed. This
limits accidental shoulder-surfing exposure even when the operator confirms.

## Value Rendering

| Condition          | Rendering                                      |
|--------------------|------------------------------------------------|
| Masked             | `••••` (bullets, regardless of content)        |
| SecretBinary       | `binary, N bytes` (bytes discarded in adapter) |
| SecretString (JSON)| Pretty-printed via `internal/props` shape-detector |
| SecretString (raw) | Raw string, verbatim                           |

## Confirm Gate

The confirm modal is **always shown**, even in read-only mode (reveal is a
read, not a write; read-only mode does not block it). The gate exists to
prevent accidental exposure in public terminals and to satisfy the spec
invariant `SecretRevealRequiresConfirm`.

## Stale Guard

`RevealScreen.Gen` is bumped on every `CloseReveal`. The async result message
`RevealResultMsg` carries the `Gen` at the time of dispatch; on arrival it is
compared against the current `Gen` — mismatches are silently dropped.

## Origin-Scope Discipline

The `SecretsValueFetcher` client is resolved from the selected row's **origin
scope** at open time (the same scope the row was fetched from). Credentials and
region are fixed for the lifetime of the reveal session.

## Gates

- `enter` only fires on the resource list with `AWS::SecretsManager::Secret`
  active and a row selected; elsewhere it falls through.
- The action is not read-only-gated (`ReadOnly: false` in the registry) — it is
  a read operation. The confirm gate inside the modal is the only gate.

## Ownership

The cluster owns the confirm/fetch/display state machine, masking toggle, JSON
pretty-print dispatch, and binary-length surfacing. `cmd/a1s` owns the hotkey
gate, origin-scope client resolution, and the overlay enum flip. `secrets.Host`
is four methods (`SetStatus`, `SetBusy`, `CloseSecretsOverlay`,
`ShowSecretsError`), compile-asserted on `*model`.

## Testing

- `internal/app/svc/secrets` package (14 tests, black-box): confirm gate, `y`
  advances to fetch, `n`/`esc` cancels, result sets `IsValueLoaded`, value
  masked on load, `r` toggles mask, value zeroed on close, stale result dropped,
  error routes to `ShowSecretsError`, binary handling (`IsBinary`, `BinaryLen`),
  `IsJSON` detection, plain string, `esc` in fetching/displaying, `OpenReveal`
  clears prior value.
- `internal/testworld/mock_secrets_test.go` (Smithy fidelity gate): real
  `secretsmanager.Client` round-trips via `httptest.Server`; verifies string
  and binary responses, not-found error, error injection, and `DescribeSecret`.
  All fixture values are FAKE (e.g. `REDACTED-DEMO`).
- All test assertions are on **structure** (phase transitions, boolean flags,
  byte counts) — **never on real or simulated secret content**.
