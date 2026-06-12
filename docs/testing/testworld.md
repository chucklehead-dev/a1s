# Testworld: Deterministic AWS Worlds for Hermetic Testing

`internal/testworld` is a1s's test-infrastructure package: a generator for
small, seeded, AWS-shaped *worlds*; an in-process HTTP mock that serves those
worlds over the real AWS wire protocols; an *oracle* describing exactly what
a correct run should observe; and tooling for swarm testing and failure
attribution. Every tier from package tests through the Bombadil terminal
property tests and the VHS demo recordings consumes the same worlds and the
same mock.

This document is the deliberate alternative to extracting testworld as a
reusable framework. `docs/recommendations/testworld-extraction.md` assessed
extraction and recommended against it: the generic part (the wire-faithful
mock) sits in a crowded neighborhood (moto, LocalStack, SDK middleware
stubs), while the differentiating part (seeded worlds + generated oracle +
swarm vectors) is most fused to a1s and least survives generalization. The
transferable value is the *pattern*, so this document captures the design in
enough detail to reapply it elsewhere, without the repo maintaining a public
API. The intended reader cares about correctness arguments — determinism,
wire fidelity, validating implementations against specifications, and the
spectrum from formal methods through property-based testing to randomized
exploration and live validation.

## Contents

1. [Why testworld exists](#1-why-testworld-exists)
2. [Architecture](#2-architecture)
3. [The fidelity argument: the Smithy gate](#3-the-fidelity-argument-the-smithy-gate)
4. [How the test tiers compose](#4-how-the-test-tiers-compose)
5. [Relationship to the Allium spec](#5-relationship-to-the-allium-spec)
6. [Determinism and reproducibility](#6-determinism-and-reproducibility)
7. [Limitations and non-goals](#7-limitations-and-non-goals)
8. [File map](#8-file-map)

## 1. Why testworld exists

a1s is a terminal UI over the AWS CloudControl API plus a widening set of
service-specific surfaces (S3 object browsing, DynamoDB queries, SQS polling,
Kinesis tailing, Lambda invoke, SSM/ECS session handoff, logs, CloudTrail,
metrics, SSO device auth). Through CloudControl and the CloudFormation
registry it browses hundreds of resource types, each defined by a JSON
schema rather than by hand-written code.

Testing that against live AWS fails on every axis at once: credentials,
fixtures, cost, speed, nondeterminism, and dangerous write paths. Testing it
with hand-stubbed per-test fakes fails differently: stubs bypass the SDK's
serializers and endpoint resolution (so they prove nothing about the wire),
they do not compose across 200+ resource types, and nobody hand-writes the
*expected answer* for a generated world.

Testworld's answer is three commitments:

- **Generated worlds, not curated fixtures.** A world is derived from a seed
  and a profile over the real CloudFormation schema corpus (`cfn_schemas/`,
  1,591 registry schemas), so coverage scales with the corpus instead of
  with fixture-writing effort.
- **A wire-faithful mock, not an interface stub.** The mock is an
  `http.Handler` that speaks the actual AWS protocols, and the application
  talks to it through the *real* `aws-sdk-go-v2` clients via standard
  `AWS_ENDPOINT_URL*` environment variables. Nothing in the app is
  test-aware.
- **A generated oracle, not frame expectations.** The generator records, at
  generation time, what a correct client must observe: the identifier
  universe, expected columns, detail keys, aliases, per-scope rows, event
  messages, chart labels. Tests assert final state against the oracle
  instead of scraping frames for hand-maintained strings.

## 2. Architecture

### The world model

`internal/testworld/types.go` defines `World`: accounts, regions, resource
types, schema fixtures, token-chained list pages, per-resource details, and
per-service fixtures for every modeled surface (log/trail events, SSM,
Lambda, Kinesis, DynamoDB, SQS, Step Functions, SNS, S3, Secrets Manager,
ECS). A world also carries:

- `Errors []MockError` — declarative fault injection matched by
  service/operation/scope/region/type, with `Times: N` for transient errors
  (the first N matching calls fail, then the fixture is consumed).
- `Mutation *MutationShaping` — how many `GetResourceRequestStatus` polls
  report `IN_PROGRESS`, and which mutations terminate `FAILED` with a typed
  `HandlerErrorCode`.
- `AWSMock` — allowed services and expected-call bounds for call accounting.
- `Config ConfigFiles` — a complete a1s v3 config plus AWS profile files, so
  a materialized world is a directory the real binary can start in.
- `Oracle` — the expected-observation record (below).

### The generator

`Generate(GenerateOptions) (World, error)` (`generator.go`) is a pure
function of `(Seed, Profile, ...)`. The corpus loader (`corpus.go`) walks up
from the working directory to find `cfn_schemas/` and keeps only
`safeForBombadil` schemas — bounded size and property count, a single
`/properties/`-prefixed primary identifier, read+list handlers — so generated
worlds stay tractable for terminal tests. Property values are synthesized
from each schema's types (`valueForProperty`), with deterministic ARNs and
tags.

Profiles (`types.go`, `Profiles`) select world shape:

- Eight curated profiles named for the UI scenario they stress:
  `list-basic`, `detail-heavy`, `columns-schema`, `group-errors`
  (multi-region group scope with one denied member listing),
  `prompt-aliases`, `resize-overlay`, `export-prefetch`, `mutation-cancel`.
- `demo` — the photogenic profile for VHS/README recordings: resource types
  are chosen deterministically (never by seed) from a recognizability
  shortlist (`demoPreferredTypes`), and identifiers are friendly env/asset
  pairs (`prod-assets`, `staging-logs`) instead of synthetic
  `type-region-NN` names — recordings should read like infrastructure, not
  like a fuzzer corpus. Demo worlds also append stub
  Lambda/Kinesis/S3/DynamoDB/SQS/Secrets fixtures so every tape has
  something to drive.
- `swarm` — swarm testing proper (Groce et al., ISSTA 2012). Instead of a
  curated bundle, seven independent feature coin-flips (`SwarmFeatures`:
  `Paginate`, `EmptyFinalPage`, `TransientErrors`, `PermanentError`,
  `MultiRegion`, `ManyTypes`, `ManyRows`) are drawn from the seed, then
  normalized (an empty final page implies pagination; a permanent error
  needs a second browsable surface). Random feature *omission* is the
  point: an always-on feature can suppress bugs in everything else. The
  drawn vector is recorded on `World.Features` for later mining.

### The oracle

`Oracle` (`types.go`) is the generator's second output: the answer key a
correct client must reproduce — active scope and kind, active type, expected
columns (computed by the same ranking the app uses: state/status first, then
name), the active type's identifier set per scope, the identifier union
across all types (Bombadil runs legitimately switch the browsed type),
detail keys per resource, the alias map, chronological log messages per
group, trail event names per resource, metric chart labels, and expected
DynamoDB table state.

This is the piece that distinguishes testworld from "a local AWS": the world
and its expected observation are generated *together*, so end-to-end tests
can assert equality against ground truth rather than plausibility against
scraped frames.

### The mock server

`NewMockHandler(world, callsPath) http.Handler` (`mock.go`) serves a world.
Dispatch handles the four protocol families the modeled services use:

- **awsQuery** (form-encoded `Action=` bodies, XML responses): STS,
  CloudFormation, SNS.
- **awsJson** (`X-Amz-Target` header, JSON bodies): CloudControl, Logs,
  CloudTrail, SSM, Kinesis, DynamoDB, SQS, Step Functions, Secrets Manager,
  ECS, CloudWatch.
- **restJson1** (URL-path routed, `restRouteForRequest` in `mock_sso.go`):
  SSO-OIDC (`/client/register`, `/device_authorization`, `/token`), the SSO
  portal (`/assignment/accounts`, `/assignment/roles` — bearer-token
  authenticated, so there is no SigV4 scope to route on), `account`
  (`/listRegions`), and Lambda `Invoke` (path-intercepted before the
  body-consuming generic dispatch).
- **restXml** (verb/path/query routed, `routeS3` in `mock_s3.go`): S3.

Where a signed request exists, the service is identified from the SigV4
credential scope (`parseCredentialScope` reads the signing name and region
out of the `Authorization` header), with quirks handled explicitly —
CloudWatch signs as `monitoring`, Step Functions as `states`, CloudControl as
`cloudcontrolapi`. Per-service operations live in `mock_<svc>.go` files, one
service per file, per the append-only ownership convention in
`docs/recommendations/service-client-convention.md`.

The mock is stateful only where a1s's flows need it: a mutex-guarded
mutation table (CloudControl mutation tokens polled through
`GetResourceRequestStatus`; successful mutations rewrite world rows
copy-on-write), SQS receive counts and deletions, SNS published messages.
`mock_mutations.go` also exports `ApplyJSONPatch`, an RFC 6902/6901 subset
used both by the mock's `UpdateResource` and directly by the tag-patch
property test in `internal/app/mutate/tag_patch_property_test.go`.

### Call accounting

Every request is appended to a JSONL call log (`CallRecord`).
`CheckCalls(world, calls)` (`mock.go`) compares the log against the world's
`AWSMock` block: expected operations must occur within their min/max bounds,
no call may hit a service outside the allowed list, and no call may go
unmatched. The matched/unmatched distinction is calibrated: deliberate
fixture errors and 404s for types the world never materialized (legitimate
related-reference peeks) count as *modeled* interactions, while an unknown
identifier on a type the world does define stays unmatched — that shape
signals an app bug. This turns the mock into a behavioral assertion: the app
made exactly the AWS calls the scenario predicts, and nothing it sent
confused the server.

### Materialization and the command-line tools

`Materialize(dir, world)` writes `scenario.json`, `oracle.json`, the a1s
config pair (`config/config.yaml`, `config/credentials.yaml`), and AWS
profile files (`aws/config`, `aws/credentials`). Four small binaries under
`internal/testworld/cmd/` wire worlds into shell-driven tiers:

```bash
# Generate a world (writes scenario.json, oracle.json, config files):
go run ./internal/testworld/cmd/gen-scenario --seed 1 --profile demo --out /tmp/demo-world

# Serve it (writes the chosen port to a JSON file, appends calls to JSONL):
go run ./internal/testworld/cmd/aws-mock \
  --scenario /tmp/demo-world/scenario.json \
  --port-file /tmp/demo-world/port.json \
  --calls /tmp/demo-world/calls.jsonl

# Verify the call log after a run (non-zero exit on failure):
go run ./internal/testworld/cmd/check-calls \
  --scenario /tmp/demo-world/scenario.json \
  --calls /tmp/demo-world/calls.jsonl
```

The fourth binary, `mine-swarm`, is covered in section 4.

## 3. The fidelity argument: the Smithy gate

A mock is only as good as its claim to speak the same protocol as the real
service. Testworld's claim rests on two enforced rules (pinned in
`docs/recommendations/service-client-convention.md`):

1. **Responses derive from generated SDK types.** Mock handlers never invent
   field names. Where a protocol prevents marshalling the generated structs
   directly — awsQuery is XML; restJson1 wire keys are the smithy model's
   camelCase member names, not the Go structs' PascalCase fields;
   CloudControl timestamps are epoch-seconds numbers that `encoding/json`
   would render as RFC 3339 — the response is *built from* the generated
   types (`ststypes.Credentials`, `cctypes.ProgressEvent`,
   `ssotypes.AccountInfo`, …) and hand-mapped to wire keys directly beside
   each field read, so every key provably exists in the model.
2. **Every modeled operation round-trips through the real SDK client.**
   `mock_test.go` and the per-service `mock_<svc>_test.go` files construct
   genuine `sts.Client`, `cloudcontrol.Client`, `sso.Client`,
   `dynamodb.Client`, etc. against an `httptest.Server` and assert the
   decoded outputs. Passing the real generated deserializer is the proof
   that the bytes match the smithy model.

```bash
go test ./internal/testworld/
```

Why this is load-bearing: every higher tier inherits its meaning from this
gate. The integration tier's claim is "the real program, over real SDK
clients, loaded exactly the oracle's rows" — which is only evidence about
the application if the mock cannot drift from the wire protocol. Without the
gate, a green suite could mean "the app agrees with our misremembering of
AWS". With it, divergence between mock and AWS is reduced to documented
semantic modeling choices (section 7), never serialization. The cost is
equally real: the gate ties testworld to `aws-sdk-go-v2` versions forever —
a major reason extraction as a public framework was declined.

## 4. How the test tiers compose

The tiers form a ladder from cheap-and-specific to expensive-and-general.
Each rung consumes the same worlds; what changes is how much of the real
system sits between the test and the assertion. `docs/TESTING.md` is the
operational guide; this section is the map.

**Package unit tests** (default `go test ./...` tier). Service cluster
packages test their logic against mock-backed clients:
`internal/app/svc/dynamodb/component_test.go` builds a small world, serves
it with `httptest.NewServer(testworld.NewMockHandler(...))`, and drives a
real `dynamodb.Client` through the component;
`internal/app/streams/sources_test.go` does the same for Logs/CloudTrail.
These are unit tests in cost but pin the SDK seam, not an interface fake.

**Property-based tests** (Hegel, also default tier). Invariants over many
inputs or state sequences: config laws, fetch-window math, stateful
navigation machines, metamorphic fetch-order convergence
(`cmd/a1s/timing_metamorphic_test.go`). Most do not need testworld, but the
seam is shared where it matters —
`internal/app/mutate/tag_patch_property_test.go` proves the app's tag-diff
patches and the mock's `testworld.ApplyJSONPatch` agree for arbitrary
generated tag states, so unit-level patch logic and mock-level patch
application cannot drift apart.

**Golden and VT tests** (`cmd/a1s`). Golden frames pin visible chrome; the
opt-in integration tier (`//go:build integration`) runs a real `tea.Program`
headlessly. The oracle pattern lives in `cmd/a1s/vt_swarm_test.go`: pinned
swarm feature vectors (token-chained pagination terminated by an empty final
page, a multi-region group scope, transparent throttle recovery), the real
program resumed into a materialized world over `AWS_ENDPOINT_URL*` env, and
the loaded list asserted *equal* to the oracle's identifier set. The
per-surface `vt_*_test.go` files (metrics, streams, S3, Kinesis, SSM, ECS,
invoke, related-references) follow the same shape.

```bash
go test -tags integration -race ./cmd/a1s
# or one case:
go test -tags integration ./cmd/a1s -run TestIntegration_SwarmWorldListMatchesOracle
```

**Bombadil terminal property tests** (`tests/bombadil/`, opt-in; requires a
source-built `bombadil` binary — see `tests/bombadil/README.md` for the
version constraints). Bombadil drives the *real compiled binary* in a real
terminal emulator with generated key/resize/wait actions and checks
properties extracted from rendered frames. The wrapper
`tests/bombadil/run-sdk-mock.sh` generates the world, starts `aws-mock`,
exports the endpoint env, injects the oracle into the spec sandbox, and runs
`check-calls` afterwards — so even a randomized terminal session ends with
"and the AWS traffic matched the scenario". The oracle-backed properties
(`tests/bombadil/lib/oracle.ts`) assert that every visible identifier
belongs to the world's identifier universe, the browsed type is one the
world defines, and the column picker mentions oracle columns.

```bash
npm run test:bombadil:sdk-mock
A1S_BOMBADIL_SWARM_PROFILE=detail-heavy A1S_BOMBADIL_SWARM_SEED=7 npm run test:bombadil:sdk-mock
npm run test:bombadil:sdk-mock:profiles   # the curated-profile matrix + summary.tsv
```

**Swarm batches and trigger/suppressor mining.** With
`A1S_BOMBADIL_SWARM_PROFILES=swarm`, each run draws *two* independent
vectors: the world's feature vector (from `A1S_BOMBADIL_SWARM_SEED`) and an
action-group subset (from `A1S_BOMBADIL_ACTION_SEED`, drawn by
`tests/bombadil/lib/swarm.ts` over six groups: resize, generic navigation,
read-only browser actions, overlay actions, picker input, write-cancel
entrypoints). The batch runner writes `summary.tsv` plus per-run
`run-identity.json`. `mine-swarm` then answers the attribution question —
*which world features and action groups correlate with failure?* — by
comparing each feature's presence rate in failing versus passing runs
(features over-represented in failures are likely triggers;
under-represented ones likely suppressors, flagged at |delta| ≥ 0.25):

```bash
A1S_BOMBADIL_NO_RESIZE=1 A1S_BOMBADIL_SWARM_PROFILES=swarm \
A1S_BOMBADIL_SWARM_SEEDS=$(seq -s, 1 50) \
npm run test:bombadil:sdk-mock:profiles

go run ./internal/testworld/cmd/mine-swarm --runs .tmp/bombadil-sdk-mock-profiles.<run-id>
```

The action subset is re-derived rather than stored: `RollActionVector` in
`internal/testworld/swarmvector.go` is a bit-exact Go port of the TypeScript
mulberry32 PRNG, pinned by shared fixtures in `swarmvector_test.go`, so a
run's full identity is just its two seeds. The opt-in
`.github/workflows/bombadil-swarm.yml` workflow runs this loop in CI and
uploads the mining report. Attribution needs tens of failures; prefer more
seeds over longer runs.

**Demo recordings** (`tests/vhs/`). The README GIFs ride the same mock:
`tests/vhs/start-demo-world.sh` generates a `--profile demo` world, starts
`aws-mock`, and exports a sourceable environment; `record-all.sh` runs every
tape in `tests/vhs/tapes/` against it. If the recordings render, the demo
world's flows still work end to end.

**Live AWS lanes.** Hermetic tiers cannot validate what the mock chooses not
to model: IAM and real credential semantics, SQS visibility-timeout
reappearance, the SSM/ECS session WebSocket protocols beyond the handoff
argv, real pagination and throttling behavior at scale, eventual
consistency. Those run against real fixtures: the opt-in live read-only
Bombadil spec (`tests/bombadil/a1s-live-readonly.ts`, fixtures under
`terraform/live-bombadil-fixtures/`), the service-fixture lanes
(`terraform/live-service-fixtures/`, strategy in
`docs/recommendations/service-live-testing.md`), and the manual smoke tests
(`docs/TESTING.md`, "Live Smoke Tests"). The division of labor is explicit:
hermetic tiers prove the application's logic against a wire-faithful model;
live lanes prove the model's residual assumptions against AWS.

## 5. Relationship to the Allium spec

`specs/a1s.allium` is the behavioral specification: entities, rules,
triggers, and 53 *surfaces* whose actor/exposure/provides declarations expand
(via `allium plan`) into 144 testable obligations. The spec-side validators
are `allium check` and `allium analyse`; the test-side ledger is
`docs/testing/surface-coverage.md`, which maps every obligation to the
test(s) that witness it — or marks it `UNCOVERED`/`PARTIAL` ("Honest Gaps,
Summarised" at the bottom is exactly that).

Testworld is the piece that makes spec obligations *executable* at the
integration boundary. An obligation like "the resource browser exposes rows
from every member scope of a group" needs a world where that is true and
checkable; a deterministic multi-region world with a per-scope identifier
oracle is precisely that. Many coverage-map rows cite testworld-backed tests
directly (the `vt_*` integration rows, the `bombadil:` rows, the
mock-round-trip rows for the `*Integration` contract surfaces).

It is worth being precise about what each layer can and cannot guarantee:

- The **spec** fixes intended behavior and exposes obligations, but says
  nothing about wire protocols or rendering. It can also run ahead of the
  implementation (the coverage map records `CopyResourceIdentifier` /
  `ShowResourceConsoleURL` as specified but unimplemented).
- The **Smithy gate** fixes wire fidelity, but says nothing about whether
  the behavior is the *intended* one.
- The **oracle tiers** connect the two: spec-derived expectations, executed
  against a world whose ground truth is known, through the real client
  stack.
- The **swarm tier** explores interleavings and feature combinations no one
  enumerated — the informal end of the spectrum, catching the
  unknown-unknowns the obligations never named.

None of these layers proves the others' premises; the composition is the
argument.

## 6. Determinism and reproducibility

Reproducibility is treated as a design constraint, not a convention:

- **Worlds are pure functions of `(seed, profile)`.** `Generate` derives
  everything from one `rand.New(rand.NewSource(seed))`. The swarm feature
  vector is drawn *first*, before any corpus-dependent draws, so it stays a
  pure function of the seed even as the corpus changes.
- **Action subsets are pure functions of `actionSeed`.** The TypeScript and
  Go mulberry32 implementations are kept bit-exact (`swarmvector.go` /
  `tests/bombadil/lib/swarm.ts`), pinned by shared fixtures, so
  `run-identity.json` (`{profile, seed, actionSeed, noResize}`) fully
  identifies a run with no stored artifacts.
- **Demo worlds are deterministic beyond the seed.** Type selection for the
  demo profile never consults the RNG, so recordings show the same world
  regardless of seed-dependent draws elsewhere; identifiers come from seeded
  permutations of the env/asset word lists.
- **The mock is deterministic by construction.** Fake credentials and
  session payloads are FNV-derived from the request
  (`deterministicSuffix`), pagination tokens are positional, metric series
  are pure functions of the query ids.
- **Declared exceptions.** Two non-determinisms are deliberate and
  documented in code: STS credential `Expiration` is `now + 1h` (sessions
  must outlive the run), and log/trail event timestamps are stamped relative
  to generation time (the app queries wall-clock-bounded "recent" windows).
- **Reproduction is a pair of env vars.** Any Bombadil sdk-mock run is
  reproduced with `A1S_BOMBADIL_SWARM_PROFILE` + `A1S_BOMBADIL_SWARM_SEED`
  (plus `A1S_BOMBADIL_ACTION_SEED` for swarm runs); any Go-tier world by
  its literal `GenerateOptions`.

Determinism is also what makes the app's *stale-result guards* testable:
because worlds and pagination are stable, tests can deliver a stale page or
detail after a scope/type/generation change and assert it is dropped
(`docs/TESTING.md`, "When adding a loader or async result"), and the
metamorphic timing test can demand identical frames across permuted message
schedules.

## 7. Limitations and non-goals

- **Not a framework.** The extraction assessment
  (`docs/recommendations/testworld-extraction.md`) concluded: ship the
  patterns (this document), keep the code internal, and only consider
  extracting the mock layer if a concrete second consumer appears. The
  worlds/oracle/config layers are a1s-shaped on purpose (`buildConfig`
  writes a1s v3 config; the oracle mirrors a1s's column ranking and panes),
  and the Smithy gate is an SDK-version-tracking commitment that only pays
  for itself when shared.
- **Scoped to the operations a1s calls.** Each `mock_<svc>.go` models the
  operations the app uses, not the service. Unmodeled operations fail
  loudly (`UnknownOperationException: operation is not modeled by this
  harness`) rather than succeeding vacuously.
- **Documented semantic simplifications.** The fixture comments in
  `types.go` are the authoritative list. Notable: SQS visibility-timeout
  reappearance is not modeled (DeleteMessage is permanent; ReceiveCount
  does increment), the SSM/ECS session WebSocket data channels are not
  modeled (only the deterministic handoff payload), DynamoDB transactions
  and batch operations are out, S3 ETags are stand-ins and presigning never
  reaches the mock, Lambda `Invoke` echoes its payload, and successful
  CloudControl mutations rewrite rows at accept time even while status
  polling is shaped `IN_PROGRESS`.
- **Error injection only, no latency shaping.** `MockError` covers
  transient/permanent fault injection; there is no latency model.
- **The oracle is browse-shaped.** It encodes what a *resource browser*
  should observe. A non-UI consumer would need a different oracle
  abstraction; this is one of the main reasons extraction was declined.
- **Corpus dependency.** Generation requires `cfn_schemas/` (refreshed via
  `tools/refs/download_cfn_schemas.sh`); the `safeForBombadil` filter means
  testworld deliberately does not exercise the largest, most reference-heavy
  schemas.
- **Hermetic by definition, not a substitute for live validation.** See the
  live-lane division of labor in section 4.

## 8. File map

| Path | What it is |
|---|---|
| `internal/testworld/types.go` | World model, profiles, swarm features, oracle, fixture types (with per-fixture semantics notes) |
| `internal/testworld/generator.go` | `Generate`, `Materialize`, profiles, demo naming, config materialization, oracle assembly |
| `internal/testworld/generator_streams.go`, `generator_metrics.go` | Event-stream fixtures and metrics-oracle stamping |
| `internal/testworld/corpus.go` | `LoadCorpus`, `DefaultCorpusDir`, the `safeForBombadil` filter |
| `internal/testworld/mock.go` | Dispatch, protocol routing, signing-scope parsing, error injection, call log, `CheckCalls` |
| `internal/testworld/mock_<svc>.go` | Per-service operations (one file per service; Smithy-gated) |
| `internal/testworld/mock_mutations.go` | CloudControl mutation table, status polling, `ApplyJSONPatch` |
| `internal/testworld/mock_test.go`, `mock_<svc>_test.go` | The Smithy fidelity gate: real-SDK round-trips |
| `internal/testworld/swarmvector.go` | Bit-exact Go twin of the Bombadil action-vector PRNG |
| `internal/testworld/cmd/{gen-scenario,aws-mock,check-calls,mine-swarm}` | CLI entry points |
| `cmd/a1s/vt_swarm_test.go` | The integration-tier oracle pattern |
| `tests/bombadil/` | Terminal PBT specs, extractors, oracle properties, swarm wrappers |
| `tests/vhs/` | Demo-world scripts and tapes riding the same mock |
| `docs/TESTING.md` | Test-tier guide and when to use which |
| `docs/testing/surface-coverage.md` | Spec obligation → test coverage ledger |
| `docs/testing/bombadil/` | Bombadil manual, triage runbook, swarm mining loop |
| `docs/recommendations/service-client-convention.md` | The per-service ownership + Smithy-gate convention |
| `docs/recommendations/testworld-extraction.md` | Why this document exists instead of a framework |
