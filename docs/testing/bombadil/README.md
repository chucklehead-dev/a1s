# Bombadil Terminal Testing

This guide captures the current plan for using Bombadil against `a1s`. The
upstream manual is kept beside this file at `docs/testing/bombadil/manual.txt`.

Bombadil's terminal support is experimental. Run these specs with a
source-built/newer `bombadil` binary that supports
`terminal test --specification`. The npm package is still useful for TypeScript
definitions, but npm scripts put `node_modules/.bin` before the normal `PATH`;
the repo wrappers skip `node_modules/.bin/bombadil` and accept
`BOMBADIL_BIN=/absolute/path/to/bombadil` as an override.

The wrappers build `a1s` and pass Bombadil an absolute executable path. Avoid
`go run ./cmd/a1s` and relative executable paths for terminal tests: manual
testing showed Bombadil may evaluate the command from an unexpected working
directory, including the operator's home directory.

## Scope

Use Bombadil for behavior that depends on a real terminal event loop and
unusual input sequences:

- Terminal resize, footer/header layout, and visible frame coherence.
- Overlay open/close routing while list/detail loads are in flight.
- Text-entry suppression of global single-character hotkeys.
- Read-only browser flows over real or fake AWS data.
- Non-submitting create/edit/delete cancel paths.

Keep pure state-machine invariants in Go/Hegel tests. The existing property
tests in `cmd/a1s/nav_property_test.go`,
`cmd/a1s/resource_list_property_test.go`, and
`cmd/a1s/column_picker_property_test.go` are cheaper and more precise for model
state that does not need the terminal runtime.

## Terminal Extractors

Bombadil terminal extractors see rows of rendered terminal text. Build a small
extractor library around `state.rows`, `state.size`, `state.lastAction`, and
`state.terminated`.

Useful extracted cells:

- `frame`: `state.rows.join("\n")`.
- `header`: the fixed shell scope rows. Row 0 starts with `Scope:` rather
  than the old one-line `a1s` breadcrumb header.
- `overlay`: parsed from legacy header badges when present, otherwise from
  shell footer tokens such as `<columns>` or visible body titles.
- `screen`: inferred from stable visible text such as `Authorize a1s`, the
  command prompt (`│🥩>` plus `tab complete`), credential/scope/alias table
  headers, the columns table (`COLUMN`, `ORDER`), the event-stream pane's
  header line (`logs(...)[1h] N events` / `history(...)[1d]`), the related
  modal title (`Related references`), the peek depth line (`peek N · type`),
  and `Identifier`.
- `footerHelp`: the bottom help/status rows.
- `listState`: visible resource identifiers, loading/fetching-more states,
  `N loaded`, and empty-resource status.
- `detailState`: detail identifier, loading state, YAML content,
  `(no properties returned)`, or formatted detail errors.
- `columnState`: visible column rows split into marked and available names.
- `dangerState`: visible mutation language such as `permanently deletes`,
  `Submit this resource`, `creating`, `updating`, or `deleting`.

Prefer facts that survive row reflow and terminal width changes. Avoid depending
on exact spacing unless the property is specifically about layout.

Extractor rules that have proven load-bearing:

- Treat `overlay` as the parsed header badge and `screen` as the visible body
  surface. Do not let a header badge alone prove the body has switched; a stale
  terminal suffix can leave `[columns]` visible after the app has returned to
  the resource list. Require body markers such as the `COLUMN`, `ORDER`
  table header before asserting column-picker body properties. When the
  header says an overlay is active but the body markers and footer agree on
  another surface, keep `overlay` as the raw header fact and infer `screen` from
  the body.
- Filter status, loading, and help rows out of list identifiers. Values such as
  `loading...`, `loading…`, `enter select`, `tab complete`, `? help`,
  `: command`, `c columns`, and `prefetch cancelled` are not
  resource rows. Status strings also should not drive screen inference unless
  they are unique to the visible body. Generators that use `hasRows()` should
  only act on actual table rows.
- Treat modal borders as chrome. Column and credential/scope modal extractors should
  strip ASCII and line-drawing border glyphs before classifying body cells.
  Titles composited into borders are chrome unless the property is specifically
  asserting visible frame labels.
- Parse table rows from visible header labels instead of assuming the first cell
  is the resource identifier. Optional mark columns can move `Identifier` away
  from column zero; use the `Identifier` header span or another stable label to
  slice row values. Group browsing can expose origin metadata as selected
  `AccountID` and `Region` columns.
- Keep the raw facts. Preserve `header`, `footer`, `statusLine`, `overlay`,
  `screen`, `list.loading`, shell breadcrumb tokens, and `lastAction`
  separately so a violation can show whether the app, extractor, or property is
  inconsistent.
- Prefer tightening extractors over weakening properties when the trace shows a
  row-classification bug. A property that passes because `loading…` counted as a
  resource row is no longer testing the intended behavior.

## Core Properties

Start with these properties in both hermetic and live specs:

- The process must not terminate unless the generated action intentionally sent
  `q!` through the command prompt or Ctrl-C.
- The frame must recover from resize: header visible, footer visible, and no
  persistent startup placeholder after initialization.
- Footer help must match the active surface. Auth and picker screens should not
  advertise browser-only actions that are gated to no-ops.
- `esc` closes an overlay before changing the underlying screen.
- Loading states eventually settle to loaded data, an empty state, or a
  formatted error within a bounded time.
- Opening a visible resource row eventually shows detail for that same
  identifier or a formatted detail error.
- In the column picker, visible column rows are unique and a row is either
  marked or available.
Live specs should add these safety properties:

- The device-authorization screen must never appear. Live tests require valid
  copied credentials and a complete active target in advance.
- The test must never submit a mutation. Live coverage should open the delete
  confirmation and cancel it. The live wrapper forces a no-op `$EDITOR` and
  `$VISUAL` defensively; visible external editor frames are still violations.
- Visible mutation-progress statuses such as `creating`, `updating`, and
  `deleting` are violations in the live read-only spec.

## Action Generators

Make generators state-aware: return only actions that are meaningful for the
current extracted screen.

General actions:

- Resize to varied dimensions, for example 40-160 columns and 10-50 rows.
- Navigation keys: up, down, `j`, `k`, page up/down, `esc`, and `?`.
- Wait/stutter actions so asynchronous loads can settle.

Resource browser actions:

- List screen: `ctrl+r` (refresh), `enter`, `:`, `c`, `P`, `ctrl+s`
  (save/export), `/` (filter prompt, including the `!`/`re:`/`~` mode
  grammar), digits `1`–`0` (local sort), `o` (related references), `l`/`H`
  (event-stream pane), and `E`. Keep `E` out of live read-only runs unless
  the terminal driver path has been proven not to route it through edit
  handling.
- Detail screen: scroll, `ctrl+r`, `/` (in-detail search), `o`, `esc`, and
  `:`.
- Event-stream pane: `r`, `[`/`]`, `f` (follow, logs only), `/` (server-side
  filter), `enter` (event peek), and `esc`. Read-only by construction.
- Related modal: navigate, `enter` (peek a jumpable row), `esc`. Peek
  overlay: scroll, `o` (chain), `esc` (pop one level).
- Command/resource prompt: type known fragments such as `credentials`,
  `scope`, `aliases`, `s3`, `iam`, `bucket`, or `instance`; include tab
  completion, up/down completion cycling, backspace, enter, and `esc`. Do not
  expect a dropdown/filter list.
- Credential/scope/alias tables: navigate and cancel by default. Do not generate
  creation, rename, or submit paths in live read-only runs.
- Columns overlay: space, ctrl+space, ctrl+\, delete, `J`, `K`, enter, and
  `esc`.

Write-surface actions:

- Hermetic specs may cover create/edit/delete cancel paths with fake providers
  and a no-op `$EDITOR`.
- Live specs may open create/edit/delete surfaces only when the next generated
  action cancels. Do not generate `y`; do not generate mutation submit paths.

## Hermetic Spec

The hermetic spec should launch a built `a1s` executable against fake providers
or a dedicated test command that starts with deterministic v3 scopes, resource
types, resources, schemas, and details. This makes the high-volume terminal
fuzzing deterministic and cheap. The maintained wrapper builds
`.tmp/bombadil-bin/a1s`, passes its absolute path to Bombadil, and writes a fresh
trace directory under `.tmp/bombadil-readonly.*` unless `BOMBADIL_OUTPUT_PATH` is
set.

```bash
npm run test:bombadil:readonly
```

Target coverage:

1. Startup to resource list.
2. List/detail navigation and refresh.
3. Command prompt and credential/scope/alias table navigation.
4. Column picker save/cancel behavior.
5. Resizes across every screen and overlay.
6. Create/edit/delete cancel paths with fake providers only.

## SDK Mock Swarm Spec

The SDK mock spec runs the real `a1s` binary against generated
CloudFormation/CloudControl data and a narrow local AWS SDK mock. It is the
default high-volume hermetic path when the behavior should exercise real SDK
serialization, endpoint wiring, type schemas, list rows, details, and grouped
listing errors without reading live AWS.

```bash
npm run test:bombadil:sdk-mock
```

The wrapper creates a scenario under `.tmp/bombadil-sdk-mock.*` unless
`BOMBADIL_OUTPUT_PATH` is set. Durable artifacts include:

- `scenario/scenario.json`: generated world, schemas, resources, errors, and
  expected AWS calls.
- `scenario/oracle.json`: visible-state oracle used by Bombadil properties.
- `scenario/config/config.yaml` and `scenario/config/credentials.yaml`: a
  complete v3 config for the generated world.
- `scenario/aws/config` and `scenario/aws/credentials`: SDK profile files
  pointed at the local mock.
- `aws-mock-calls.jsonl`: every modeled SDK call observed by the mock.
- `aws-mock-call-report.json`: post-run call coverage and unmatched-call
  report.
- `trace.jsonl`: Bombadil's terminal trace and violations, when present.

Select deterministic swarm profiles with environment variables:

```bash
A1S_BOMBADIL_SWARM_SEED=42 \
A1S_BOMBADIL_SWARM_PROFILE=columns-schema \
npm run test:bombadil:sdk-mock
```

Run the full profile matrix with:

```bash
npm run test:bombadil:sdk-mock:profiles
```

The profile runner creates `.tmp/bombadil-sdk-mock-profiles.<run-id>/`, runs
each profile/seed into a separate output directory, and writes `summary.tsv`.
It continues through failures by default. Use
`A1S_BOMBADIL_SWARM_FAIL_FAST=1` to stop on the first failure, or set
`A1S_BOMBADIL_SWARM_PROFILES` and `A1S_BOMBADIL_SWARM_SEEDS` to space- or
comma-separated subsets.

Current profiles:

- `list-basic`: resource-list loading, refresh, marking, and read-only browse
  actions.
- `detail-heavy`: biases toward detail opens and automatic `GetResource`
  coverage.
- `columns-schema`: selects schema-rich resource types and biases column-picker
  actions.
- `group-errors`: browses a generated group where one member region returns a
  modeled `ListResources` error.
- `prompt-aliases`: generates multiple resource-type aliases and biases command
  prompt/palette actions.
- `resize-overlay`: increases resize pressure while overlays are open.
- `export-prefetch`: biases save/export and prefetch-warning surfaces.
- `mutation-cancel`: permits create/edit/delete entrypoints only for cancel-flow
  coverage; generated properties still prohibit submitted confirmations and
  mutation progress.
- `demo`: photogenic single-region world for VHS/README recordings — one
  recognizable resource type picked deterministically and friendly
  identifiers (`prod-assets`, `staging-logs`, …) instead of synthetic
  type-region-NN names. Not part of the swarm batches.
- `swarm`: swarm testing proper (Groce et al., ISSTA 2012). The world is
  composed from independent seeded coin flips over a feature vector
  (pagination with optional empty terminal page, transient throttles,
  a permanent denial, multi-region grouping, many types/rows — recorded as
  `swarmFeatures` in `scenario.json`), and each run enables a random SUBSET of
  the action groups, derived from the same seed (override with
  `A1S_BOMBADIL_ACTION_SEED`). Random feature OMISSION is the point: an
  always-on feature or always-available action can suppress bugs in
  everything else (frequent refresh masks stale-result bugs; esc masks
  deep-stack bugs).

### Swarm Run Identity And Mining

Every swarm run is re-derivable from its seeds. `run-identity.json` records
`{profile, seed, actionSeed, noResize}`; the action subset is a pure function
of `actionSeed` (`tests/bombadil/lib/swarm.ts`, with a bit-exact Go twin in
`internal/testworld/swarmvector.go` pinned by shared fixtures). After a batch:

```bash
A1S_BOMBADIL_NO_RESIZE=1 A1S_BOMBADIL_SWARM_PROFILES=swarm \
A1S_BOMBADIL_SWARM_SEEDS=$(seq -s, 1 50) \
npm run test:bombadil:sdk-mock:profiles

go run ./internal/testworld/cmd/mine-swarm --runs .tmp/bombadil-sdk-mock-profiles.<run-id>
```

The miner ranks every world feature and action group by failing-vs-passing
presence delta — likely triggers and suppressors — turning a batch of
violations into minimal-repro hypotheses before anyone reads a trace. Small
batches are noisy; attribution needs tens of failures, so prefer more seeds
over longer runs. The opt-in `Bombadil Swarm` GitHub Actions workflow runs
the same loop with artifacts.

Keep `A1S_BOMBADIL_NO_RESIZE=1` for swarm batches until the upstream resize
capture race is fixed; resize-enabled failures are otherwise dominated by
emulator tearing rather than new signal.

### Spec Sandbox And Property Calibration

Two hard-won rules, both verified against the source-built binary:

1. The spec sandbox exposes NEITHER `process.env` NOR `require`/`fs`, at load
   or evaluation time. Environment variables never reach a spec. Run
   configuration (profile, action seed, the oracle CONTENT) is injected by a
   generated wrapper spec that calls `setRunConfig()`
   (`tests/bombadil/lib/runconfig.ts`); consumers must read it lazily inside
   action/property callbacks, never at module load (ESM hoisting runs the
   real spec's modules before the wrapper body).
2. Extractors are reverse-parsers of rendered text, and `always`-properties
   over scraped frames must tolerate transient frames and data coincidences.
   The recurring failure modes, each found by swarm runs: scanning past the
   body box into footer chrome; clipped placeholder rows; ellipsis-truncated
   cells failing exact matches; half-painted overlays; and resource DATA
   matching chrome words (a `LifeCycleState` cell rendering `deleting` is not
   mutation progress — anchor detectors on the status line or other
   unambiguous chrome, and guard on settled frames before asserting).

When a swarm violation appears, suspect the extractor or property calibration
first, the app second — but verify against the captured frame either way; the
frame decides.

The mock intentionally implements only the calls `a1s` uses for browsing:
`sts:GetCallerIdentity`, `cloudformation:ListTypes`,
`cloudformation:DescribeType`, `cloudcontrol:ListResources`, and
`cloudcontrol:GetResource`. Add a modeled operation only when the app starts
using it; unknown services, operations, unmatched resources, and failed
minimum-call expectations are reported in `aws-mock-call-report.json`.

Generated resource types come from `cfn_schemas/`, but the generator filters the
corpus to schemas that are useful for terminal fuzzing: small top-level property
sets, one simple primary identifier, list/read handlers, and bounded `$ref`
counts. This is deliberate; the goal is to find terminal and AWS-wiring bugs,
not to exhaustively parse every CloudFormation type.

## Live AWS Spec

The live AWS spec is opt-in and read-only. It is for local or scheduled runs in
an environment where SDK or assumed-role credentials are already configured and
valid. SSO-backed live tests require extra harness support to enter the
credentials passphrase at startup when `credentials.yaml` is encrypted.

Recommended prerequisites:

- `A1S_BOMBADIL_LIVE=1` to acknowledge live AWS usage.
- `A1S_LIVE_CONFIG_DIR=/path/to/a1s/config` pointing at a config directory with
  complete `config.yaml` and `credentials.yaml` when the config uses SSO. SDK
  and assume-role-only configs may use an empty credentials file.
Run live tests against a copied config directory, not the user's real config
directory. The app may refresh SSO tokens and persist the refreshed token; a temp
copy keeps the run from mutating the operator's long-lived files.

Use conservative fetch settings:

```bash
A1S_BOMBADIL_LIVE=1 \
A1S_LIVE_CONFIG_DIR=/path/to/a1s/config \
npm run test:bombadil:live
```

The live wrapper copies `config.yaml` and `credentials.yaml` to a temp config
directory, builds `.tmp/bombadil-bin/a1s`, passes its absolute path to Bombadil,
and runs the app with conservative fetch settings:

- `--page-size 5`
- `--prefetch-pages 0`
- `--prefetch-ahead 5`
- `--detail-fetchers 1`
- `--rate 1`

Live read-only coverage should include:

1. Resume from copied SSO token and complete active target without device auth.
2. Credential, scope, and alias table open/cancel flows.
3. Resource type palette load and selection.
5. CloudControl `ListResources`, list refresh, and pagination.
6. Detail open and refresh through `GetResource`.
7. Column picker schema load through `DescribeType`.
8. Delete confirmation cancel. Create/edit cancel paths only when a no-op editor
   wrapper is in place.

Do not submit create, update, delete, credential/scope creation, or alias rename paths in
live generators.

## GitHub Actions Live Workflow

`.github/workflows/bombadil-live.yml` is a manual `workflow_dispatch` workflow
for live read-only Bombadil runs using the lane-B CI topology. The OIDC step
assumes the lane-B role pinned by the `A1S_CI_LIVE_ROLE_ARN` repository
variable (session region from `A1S_CI_REGION`); there is no manual role-ARN
input. The workflow then writes a real AWS config file with per-account
`sandbox-N-readonly` and `sandbox-N-poweruser` profiles (`role_arn` +
`credential_source = Environment` chaining over the `A1S_CI_ACCOUNT_IDS` and
`A1S_CI_FIXTURE_REGIONS` repository variables, session name
`a1s-bombadil-live`), exported via `AWS_CONFIG_FILE`. It installs Bombadil
through Nix, builds `a1s`, and writes a temporary v3 config whose region
scopes browse through `sdkProfile` credentials pointing at the readonly
profiles, plus one a1s-native `assumeRole` credential against the fixture role
so both credential providers stay covered. Bombadil trace output is uploaded
as an artifact.

Terraform fixtures live under `terraform/live-bombadil-fixtures/`. Apply them
outside the workflow in four AWS accounts to create free-tier/no-charge resources
such as S3 buckets, VPCs, subnets, security groups, IAM policies, and read-only
test roles. The workflow expects those fixture roles to exist and does not create
or destroy infrastructure.

## Preflight

A live test wrapper should fail before launching Bombadil when:

- `A1S_BOMBADIL_LIVE` is unset.
- `config.yaml` does not contain a complete v3 active scope, referenced
  credential/scope definitions, and resource type.
- `credentials.yaml` does not contain encrypted token material for referenced
  SSO registration credentials when the config uses SSO.
- The harness cannot provide the startup credentials passphrase for an encrypted
  SSO credentials file.
- The token cannot be refreshed without device authorization.

The preflight can be implemented as a small Go or shell wrapper. It should copy
the config directory to a temp location, set a no-op `$EDITOR` for cancel-flow
coverage, and pass temp config/cache paths to `a1s`.

## Diagnosing Violations

Bombadil writes newline-delimited JSON traces under the configured output path,
for example `.tmp/bombadil-live.XXXXXX/trace.jsonl`. Start with the violation
line, then inspect the surrounding actions and extracted facts.

```bash
rg -n '"violations":\[\{' .tmp/bombadil-live.XXXXXX/trace.jsonl
```

For a compact action timeline:

```bash
TRACE=.tmp/bombadil-live.XXXXXX/trace.jsonl node <<'NODE'
const fs = require("fs");
const lines = fs.readFileSync(process.env.TRACE, "utf8").trim().split("\n");

for (let i = Math.max(0, lines.length - 40); i < lines.length; i += 1) {
  const e = JSON.parse(lines[i]);
  const s = e.snapshots?.[0]?.value ?? {};
  const t = e.action?.TypeText?.text;
  let action = JSON.stringify(t ?? e.action);
  if (t === "\u001b") action = "ESC";
  if (t === "\r") action = "ENTER";
  if (t === "") action = "IDLE";
  console.log(
    String(i + 1) +
      ": action=" + action +
      " screen=" + s.screen +
      " overlay=" + s.overlay +
      " loading=" + (s.list && s.list.loading) +
      " first=" + JSON.stringify(s.list && s.list.firstIdentifier) +
      " status=" + JSON.stringify(s.statusLine) +
      " header=" + JSON.stringify(s.header),
  );
}
NODE
```

Classify the failure before changing code:

1. If `header` or `footer` contains an old overlay/action suffix that disagrees
   with the visible body, suspect a terminal clearing bug. Fix the renderer to
   write clear-to-end (`ESC[K`) for the affected line and add a focused Go
   regression near `cmd/a1s/layout_edge_test.go`. If a shorter footer is glued
   to the previous footer, for example `? helpc columns`, clear the fully
   assembled root frame after `lipgloss.JoinVertical`; clearing only subviews can
   still leave a tail after the final join/padding pass. Assert this with raw
   `View().Content`, not an ANSI-stripped golden.
2. If `screen` is inferred from stale or partial text, tighten
   `tests/bombadil/lib/extractors.ts`. Visible body markers should drive
   surface-specific properties; header badges are useful context but can be
   contaminated by terminal tails. If the body is the resource list but the
   header still carries `[columns]` or `[scope]`, keep `overlay` as the header
   fact and make `screen` follow the body.
3. If `list.firstIdentifier` is `loading…`, help text, or a status line, fix
   the row parser before changing generators. Row-sensitive actions such as
   `enter`, `e`, or delete-confirm entrypoints must not fire against non-row
   text. Status text such as `prefetch cancelled` or
   `no loaded resources to export` belongs to status/list parsing; do not use it
   as a modal body marker.
4. If `list.firstIdentifier` is a scope alias, mark glyph, or origin value,
   inspect optional table columns before changing generators. The extractor
   should locate `Identifier` by the rendered header, not by split-cell position
   in an unmarked single-scope table.
5. If the live trace reaches `device-auth`, mutation progress, credential/scope
   creation, alias rename, or a submitted confirmation, treat it as a safety failure
   first. Check the generator for forbidden quit/submit paths (`q`, `q!`,
   Ctrl-C, `y`) and confirm that the run used copied credentials.
6. If the property is correct and the extractor is faithful, reduce the failure
   to a Go regression when possible. Terminal suffix bugs belong in view tests;
   state-transition bugs usually belong in the pure-state or Hegel suite.

After a fix, run the cheapest relevant checks first:

```bash
go test ./cmd/a1s
npm run test:bombadil:types
npm run test:bombadil
```

For extractor or action-generator changes, also run a short read-only terminal
smoke when Bombadil is available:

```bash
BOMBADIL_TIME_LIMIT=3s npm run test:bombadil:readonly
```

Run `go test ./...` before committing app changes. Re-run the live Bombadil
spec only in an environment with valid cached credentials and network access.
