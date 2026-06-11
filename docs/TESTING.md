# Testing Guide

This guide explains the test tiers, golden workflow, and verification choices
for `a1s`.

## Standard Verification

Use these commands as the normal verification baseline:

```bash
gofmt -l ./cmd/a1s ./internal
go vet ./...
go test ./...
```

`gofmt -l` must print nothing.

Use the integration tier when a change needs real command execution:

```bash
go test -tags integration -race ./cmd/a1s
```

Use live smoke tests when terminal behavior, real AWS behavior, editor
interaction, or mutation flow must be checked manually. See
`docs/live-smoke-tests.md`.

Use `docs/testing/bombadil/` for the Bombadil terminal-testing plan, including
the upstream manual, terminal extractors, read-only properties, action-generator
guidance, and the opt-in live AWS fuzzing guardrails.

## Default Test Tier

The default suite is pure-state and command-free. Helpers such as `step(m, msg)`
and `drive(m, ...msgs)` apply messages through `Update` and discard returned
`tea.Cmd`s. That means no goroutines start and no async AWS work runs.

Default tests are appropriate for:

- Synchronous state transitions.
- Routing and overlay teardown.
- Global key handling.
- `textEntryFocused()` suppression.
- Stale-result drops.
- Pure rendering from model state.
- Internal package behavior.

Default view tests treat `View()` as a pure function of model state. Build the
model in a known state, render once, and compare output.

## Browse Package Unit Tests

The carved clusters (`internal/app/browse`, `internal/app/mutate`,
`internal/app/contexts`) take Host facades instead of `*model`, so their pure
logic — scope/stamp staleness, column projection, row building, the picker's
choice list, temp-file policy, export paths/slugs, credential resolution,
the SSO token state machine, device-auth polling — has real unit tests in
the packages themselves. Whole-model behavior (routing, golden frames, property
machines, the harness) stays in `cmd/a1s`, which implements `browse.Host` on
the root model; the import direction only works that way.

## Hegel Property Tests

Hegel property-based tests run in the default `go test ./...` tier. Use them
when a behavior is better described as an invariant over many inputs or many
state transitions than as a single example.

Current examples:

- `internal/config/config_property_test.go`: plain properties for config
  defaulting, token expiry, and scope completeness.
- `internal/fetch/fetch_property_test.go`: plain properties for detail-window
  math and stateful machines for cache and observed-column bookkeeping.
- `cmd/a1s/nav_property_test.go`: stateful root-model navigation, scope, and
  render invariants.
- `cmd/a1s/resource_list_property_test.go`: stateful resource-list and
  column-picker interaction invariants.
- `cmd/a1s/column_picker_property_test.go`: focused column-picker state machine
  coverage.
- `cmd/a1s/timing_metamorphic_test.go`: metamorphic fetch-order convergence —
  a fixed set of page/detail messages delivered in random valid interleavings
  must render identically to the canonical ordering. Use this metamorphic
  shape (same input SET, permuted SCHEDULE, identical outcome) whenever a
  handler's correctness claims order-independence; scrub genuinely transient
  chrome (the activity gauge) before comparing frames.

Use plain `hegel.Test` properties for pure functions and compact data laws:
idempotence, monotonicity, boundary handling, injective keys, sorted/deduped
sets, and in-bounds ranges.

Use `hegel.RunStateful` when the interesting behavior is a sequence. Model
actions as `Rule*` methods and stable facts as `Invariant*` methods. Rules may
mutate the test machine; invariants must not. Gate rules with `tc.Assume` when a
transition is only legal from some states.

For `cmd/a1s` model machines, keep the default-tier contract intact:

- Build hermetic models with temp-dir stores and fake providers.
- Drive synchronous paths through `Update` or direct transition helpers.
- Ignore returned `tea.Cmd`s; do not start a Bubble Tea program or run async AWS
  work.
- Add a render invariant such as `InvariantRenderTotal` when generated state
  sequences should prove `View()` stays total.
- Keep generated domains small and overlapping so sequences are fast,
  deterministic, and likely to collide in maps or state machines.

Hegel's stateful runner inspects machine methods by signature. Only `Rule*` and
`Invariant*` methods should take a lone `hegel.TestCase`; shared draw helpers
must be free functions or methods with a different signature.

Prefer property tests for load-bearing invariants that example tests can miss:
stale messages must not mutate current state, cursor/selection state must remain
valid, generated table rows must match selected columns, cache keys must not
collide, and resolved configuration must stay within usable ranges. Keep golden
tests for visible frame contracts and integration tests for command execution.

## Bombadil Terminal Tests

Bombadil terminal testing is a separate opt-in tier. It drives the real terminal
process with generated key, text, wait, and resize actions, then checks
visible-state properties extracted from terminal rows. Keep the durable runbook
and upstream manual in `docs/testing/bombadil/`.

Use Bombadil for real terminal behavior that pure-state Go tests do not cover:
resize recovery, overlay routing under asynchronous loads, text-entry hotkey
suppression, and read-only live AWS browser flows. Keep destructive or mutating
AWS paths out of live Bombadil specs unless they are explicitly scoped to cancel
paths.

Assertion-layer principle, learned the hard way: Bombadil extractors are
reverse-parsers of rendered text, so frame-scraped properties must tolerate
transient frames (half-painted overlays, truncation) and data coincidences
(resource cells legitimately containing words like `deleting`). Prefer
model-state assertions for anything that is not literally about rendering —
the integration tier and the Go property tests assert on ground truth and
carry far higher signal. When a Bombadil violation appears, suspect the
extractor or property calibration first and verify against the captured
frame; see `docs/testing/bombadil/README.md` ("Spec Sandbox And Property
Calibration") for the recurring failure modes and the swarm batch + mining
loop.

Use the npm wrappers rather than invoking Bombadil directly:

```bash
npm run test:bombadil:types
npm run test:bombadil:readonly
npm run test:bombadil:sdk-mock
A1S_BOMBADIL_LIVE=1 A1S_LIVE_CONFIG_DIR=/path/to/a1s/config npm run test:bombadil:live
```

The wrappers use a source-built/newer `bombadil` binary from `PATH` (or
`BOMBADIL_BIN`), build `.tmp/bombadil-bin/a1s`, and pass an absolute executable
path to Bombadil. Do not use `go run ./cmd/a1s` for Bombadil terminal tests.

`test:bombadil:sdk-mock` also generates a deterministic CloudFormation-schema
world, starts a local AWS SDK mock for the browsing calls `a1s` uses, and checks
the mock call log after Bombadil exits. Reproduce data/action choices with
`A1S_BOMBADIL_SWARM_SEED` and `A1S_BOMBADIL_SWARM_PROFILE`.

## Golden Workflow

When a change intentionally affects visible output:

```bash
go test ./cmd/a1s
go test ./cmd/a1s -update
go test ./cmd/a1s
```

First run the test without `-update` and inspect the plain-text diff. Then accept
the new snapshots with `-update`, and review the full golden diff before
finishing.

Shared helpers live in `cmd/a1s/harness_test.go` (the canonical home — topical
test files keep only screen-specific helpers):

- `newTestModel(t)`: temp-dir store and fixed `100x30` size.
- `withSession(m)` / `browsing(t)` / `browsingWithRows(t)`: a fixed session,
  parked on the resource list, optionally with sample rows loaded.
- `step(m, msg)` / `drive(m, ...msgs)`: pure-state drivers (Cmds discarded).
- `frame(m)`: render and strip ANSI.
- `hotkey(r)` / `keyPress(code, text)` / `keyName(code)` / `spaceKey()` /
  `ctrlSpaceKey()`: KeyPressMsg constructors matching the terminal driver.
- `assertGolden` (expect_test.go): compare against snapshot.
- `drain` (fake_getter_test.go): adapt streamed fetch results into messages.

Reuse sample-data helpers. Do not construct root models from scratch when an
existing helper expresses the intended setup.

Use state-transition assertions instead of goldens for logic-heavy behavior that
does not need a frame diff.

Layout-extreme goldens live under `cmd/a1s/testdata/layout/`.

## Terminal UI Changes

Terminal UI changes usually need more than one test surface. Pick the smallest
set that proves the behavior and keeps future refactors honest:

- Routing, hotkeys, prompt suppression, modal teardown, and startup flow:
  default `cmd/a1s` tests that drive `Update` synchronously.
- Table invariants such as cursor bounds, selected-column shape, horizontal
  column windows, filtering, mark state, and row-key stability: Hegel stateful
  tests or focused package tests.
- Header, footer, breadcrumb, prompt, modal, border, color, or row-highlight
  output: golden tests, including edge-size goldens when chrome sizing changes.
- Async fetch/export/detail behavior: stale-result guard tests plus package
  tests for shared fetch or rate-limit helpers.
- Real terminal reflow, prompt/modal layering, line clearing, or live browsing:
  Bombadil or live smoke tests.

When a terminal change alters operator-visible behavior, update the owning
`docs/screens/` or `docs/components/` page and `specs/a1s.allium` in the same
change. Keep docs current-state oriented; do not leave a completed plan as the
only description of the behavior.

## Integration Tier

The integration tier is opt-in and build-tag gated:

```bash
go test -tags integration -race ./cmd/a1s
```

These tests live in `cmd/a1s/vt_test.go` and `cmd/a1s/vt_swarm_test.go` behind
`//go:build integration`. `startVT` drives a real `tea.Program` with `p.Run()`
headlessly, so commands actually run.

Use this tier for behavior that cannot be tested by discarding commands, such as
Init focus, resume flow that depends on command execution, and real event-loop
interactions.

`vt_swarm_test.go` is the oracle pattern: a pinned testworld swarm world
served by an in-process `httptest` mock, real SDK clients resolved through
env, and the FINAL MODEL validated against the generator's oracle (loaded
identifiers must equal the oracle set exactly). Prefer this shape — model
state against a generated oracle — over frame scraping for new end-to-end
coverage; it survives UI evolution and its failures are almost always real.

Keep the tier minimal. It should cover command-running regressions, not duplicate
the default pure-state suite.

## Live Smoke Tests

Manual live smoke tests are intentionally short and high-signal. They cover
runtime wiring, terminal layout, real AWS calls, editor handoff, and optional
write-path behavior.

Run them from `docs/live-smoke-tests.md` when a change touches:

- Runtime construction.
- AWS SSO or CloudControl loading.
- Resource list/detail flow.
- Editor create/update flow.
- Mutation waiters and refresh behavior.
- Terminal layout and overlays.
- Debug logging or panic recovery evidence.

Optional write-path checks must use disposable resources and permissions the
operator is comfortable mutating.

## Choosing A Test

- Pure function or package behavior: table test in the owning package.
- Model state transition without command execution: default `cmd/a1s` test using
  `step` or `drive`.
- Order-independence of async result handling: metamorphic test (permute the
  message schedule, demand identical outcomes).
- Visible frame change: golden test.
- Real command execution: integration test; end-to-end data correctness:
  the testworld-oracle pattern (`vt_swarm_test.go`).
- Unknown-unknowns hunting: the Bombadil swarm batch + `mine-swarm`
  attribution loop (see `docs/testing/bombadil/README.md`).
- Real terminal, AWS, editor, or mutation behavior: live smoke test.

When adding a loader or async result, include a stale-result guard test where the
old result is delivered after scope, type, or generation changes.

When changing view layout, include both normal-size and edge-size coverage if the
change affects chrome, footer measurement, table height, or wrapping.
