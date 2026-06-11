# Testworld Extraction Assessment

Status: assessment only. No code was extracted or refactored to produce this
document. It evaluates whether `internal/testworld` (and, optionally, the
hegel world-drawing helpers) should become a standalone, reusable Go
module/framework that projects other than a1s could adopt.

Base reviewed: commit `551420b`. The package is ~6,600 lines of Go across the
generator, corpus loader, the smithy-faithful local AWS mock (split across
`mock*.go`), swarm feature vectors + the trigger/suppressor miner, the oracle,
and four `cmd/` entry points. Production (non-test) code imports exactly two
a1s packages — `internal/config` and `internal/refs` — plus eleven
`aws-sdk-go-v2` service clients and their `types` subpackages.

## TL;DR Recommendation

**Recommended: Shape (c) now, Shape (b) later if external pull materializes.**
Ship the *patterns* first (a blog post + the existing docs/skill), keep the
code in a1s. Hold the option to extract the **mock layer only** (Shape b) into
a small `chucklehead-dev/awswire` module *iff* a real second consumer appears.
Do **not** extract the full framework (Shape a) speculatively: the worlds,
oracle, and config materialization are a1s-shaped, the differentiator (seeded
worlds + oracle + swarm) is the part that *least* survives generalization, and
the smithy fidelity gate is a permanent maintenance tax that only pays for
itself when shared across teams that don't yet exist.

The single highest-value, lowest-cost move is **#3 below (write the swarm +
oracle pattern up publicly)**. The code-extraction options are all net-negative
on effort/benefit until there is a named external user.

---

## 1. What's Generic vs A1S-Specific

Inventory of each piece, with the precise coupling points called out.

### Fully generic (no a1s knowledge; reusable as-is)

- **The mock protocol layers / dispatch** (`mock.go`). The request router is
  pure AWS wire knowledge: it distinguishes awsQuery (XML `Action=` bodies),
  awsJson (`X-Amz-Target`), and restJson1 (URL-path routed: SSO-OIDC, SSO
  portal, `account`, Lambda Invoke) and demultiplexes by SigV4 credential scope
  (`parseCredentialScope`) or path. `operationForRequest`, `serviceForRequest`,
  `restRouteForRequest`, the XML/JSON writers, and `xmlEscape` carry zero a1s
  concepts. This is the most reusable core in the package.
- **Error/latency shaping** (`MockError`, `mockError`). Service/operation/
  scope/region/type matching with `Times: N` transient semantics is a generic
  fault-injection table. (No latency shaping exists today — only error
  injection; "latency" in the brief is aspirational.)
- **The mutation request table + JSON-Patch applicator** (`mock_mutations.go`).
  CloudControl create/update/delete with token-polled `GetResourceRequestStatus`,
  copy-on-write row rewrites under a mutex, and an RFC-6902/6901 patch subset
  (`ApplyJSONPatch`, exported). The patch engine is general; the CloudControl
  framing is AWS-generic (not a1s-specific).
- **Per-service smithy-faithful handlers** (`mock_sso.go`, `mock_streams.go`,
  `mock_account.go`, `mock_ssm.go`, `mock_lambda.go`). Each models real AWS
  operations against world fixtures; none encode a1s behavior. They are,
  however, scoped to "the operations a1s happens to call" — see below.
- **Call records / CheckCalls** (`CallRecord`, `CallReport`, `CheckCalls`,
  `LoadCalls`). Observed-vs-expected call accounting with allowed-service and
  unmatched-call detection. Generic AWS-call assertion machinery.
- **The swarm miner** (`cmd/mine-swarm`) and **swarmvector** (`swarmvector.go`).
  The Groce-style trigger/suppressor attribution (presence-rate delta in
  failing vs passing runs) is a generic *technique*. The *vectors* it mines are
  a1s-specific (see below), and `RollActionVector` is a bit-exact port of a
  Bombadil TypeScript PRNG (`tests/bombadil/lib/swarm.ts`) — coupled to a1s's
  Bombadil action groups, not the mock.

### Generic shape, AWS-corpus-coupled

- **The world generator** (`generator.go`). The *mechanism* (seeded RNG →
  deterministic resource rows + details + pages) is generic, but it is built
  on the **`cfn_schemas/` corpus** (1,591 real CloudFormation resource-type
  schemas, ~16 MB). `LoadCorpus`/`DefaultCorpusDir` walk up the tree looking
  for a `cfn_schemas` directory; `safeForBombadil` filters by schema size,
  property count, `$ref` count, and a single `/properties/`-prefixed primary
  identifier. Anyone reusing the generator must ship or download that corpus
  (`tools/refs/download_cfn_schemas.sh`). The corpus is shared with
  `internal/props` and `internal/refs`, so it is not a testworld asset per se —
  it's an a1s-wide fixture.
- **Value generation** (`valueForProperty`, `generatedProperties`). Schema-type
  → fake-value synthesis is generic JSON-Schema fakery, with a few a1s-flavored
  conveniences (deterministic ARNs, `Tags` with `Name`/`Env`, `Region`
  passthrough).

### A1S-specific (would have to be parameterized or left behind)

- **Config materialization** (`buildConfig`, `Materialize`). This is the
  hardest coupling: `buildConfig` writes a complete **a1s v3 config**
  (`config.DefaultConfig`, `Credential`/`SDKProfileCredentialProvider`,
  `RegionScope`/`GroupScope`/`ScopeAliasReservation`, `ActiveScope`, `Views`,
  `Fetch` tuning) plus AWS profile files. `Materialize` writes `config.yaml`,
  `credentials.yaml`, `aws/config`, `aws/credentials`. This is purely a1s's
  on-disk contract and cannot travel without either dropping it or making it a
  pluggable hook.
- **The Oracle** (`Oracle` struct + how the generator fills it). The oracle is
  **a1s-browse-shaped**: `ExpectedColumns` is computed by `preferredColumns`/
  `columnRank` to mirror a1s's column ranking (state/status first, then name);
  `ActiveScope`/`ActiveScopeKind` mirror a1s scope kinds; `IdentifiersByKey`,
  `DetailKeys`, `Aliases`, `LogMessagesByGroup`,
  `TrailEventNamesByResource`, and `MetricChartLabels` each mirror a specific
  a1s view/pane. The oracle is the project's *differentiator*, and it is also
  the piece that least generalizes — it encodes "what a1s should render."
- **Profiles and swarm feature vectors** (`types.go`, `generator.go`). The
  curated profiles (`list-basic`, `detail-heavy`, `columns-schema`,
  `group-errors`, `prompt-aliases`, `resize-overlay`, `export-prefetch`,
  `mutation-cancel`, `demo`) are named for a1s UI scenarios. `SwarmFeatures`
  (paginate, empty-final-page, transient/permanent errors, multi-region,
  many-types/rows) are generic-ish AWS-listing knobs, but they exist to stress
  *a1s's loader/pager*, and the normalization rules ("PermanentError needs a
  second browsable surface") are tuned to keep a1s's oracle browsable.
- **`refs` coupling** (`relationPairTypes`, `seedRelation`). The
  related-resource pair feature reads a1s's embedded reference catalog
  (`internal/refs`) to seed jumpable references. Only active under
  `GenerateOptions.RelationPair`; the rest of the generator does not need it.
- **The Bombadil wiring** (`run-sdk-mock.sh`, `tests/bombadil/lib/swarm.ts`).
  Out of scope for the Go module but the swarm miner's input format
  (`summary.tsv`, `run-identity.json`) is defined by these scripts.

### Coupling summary

| Layer | Coupling | Extractable? |
|---|---|---|
| Wire dispatch / writers (`mock.go`) | none | clean |
| Error injection (`MockError`) | none | clean |
| Mutation table + JSON-Patch | none (AWS-generic) | clean |
| Per-service handlers | "ops a1s calls" only | clean, but scoped |
| Call records / CheckCalls | none | clean |
| Generator mechanism | `cfn_schemas` corpus | needs corpus |
| Value synthesis | minor a1s conveniences | clean-ish |
| `buildConfig` / `Materialize` | **a1s v3 config** | a1s-only → hook or drop |
| Oracle | **a1s views/panes** | a1s-only → hook or drop |
| Profiles + swarm vectors | a1s UI scenarios | rename/generalize |
| Relation pairs | `internal/refs` | optional feature |
| Swarm miner / action vector | Bombadil TS twin | technique generic, vectors a1s |

The clean cut is **above `buildConfig`/`Materialize` and the Oracle**: the mock
+ world-data + fault-injection + call-accounting is generic; the
config-materialization and oracle are a1s's.

---

## 2. Extraction Shapes

### (a) Full framework repo — `chucklehead-dev/testworld`

a1s becomes the first consumer via `go.mod`; the worlds, oracle, mock, swarm,
and miner all live in the new module.

- **API surface**: `Generate(GenerateOptions) (World, error)`,
  `Materialize`, `LoadCorpus`, `NewMockHandler(World, callsPath) http.Handler`,
  `LoadWorld`/`LoadCalls`/`CheckCalls`, `RollActionVector`, the `cmd/`
  binaries. Essentially today's exported surface.
- **What a1s imports**: everything it imports today, but from the external
  module path instead of `internal/`.
- **Migration cost**: high. The module would have to either (i) keep depending
  on a1s's `config` and `refs` packages — impossible without an import cycle or
  inverting the dependency — or (ii) replace `buildConfig`/`Materialize` and
  the relation-pair feature with injected hooks/interfaces, and parameterize
  the oracle's column ranking. That is a real refactor of the two pieces that
  are *most* a1s-shaped. Plus repo bootstrap, CI, the `cfn_schemas` corpus
  decision (vendor 16 MB? download script? embed a tiny sample?), and keeping
  a1s green through the cutover.
- **Maintenance burden**: highest. The **smithy fidelity gate** (every modeled
  operation round-trips through the *real* generated SDK client in
  `mock_test.go`) means the module tracks `aws-sdk-go-v2` versions **forever**,
  across 11 services. A consumer pinning a different SDK version than the module
  is a support matrix. The oracle/config hooks are new public API that must be
  versioned.
- **Versioning coupling with `aws-sdk-go-v2`**: severe. The mock's correctness
  is *defined by* the generated types; a `v2` SDK minor bump can change wire
  shapes, enum values, or serializer paths. The module's `go.mod` would
  effectively dictate (or fight) consumers' SDK versions.
- **Verdict**: not justified speculatively. You take on the maintenance tax and
  the generalization refactor up front, for zero current external benefit.

### (b) Extract the MOCK layer only — `chucklehead-dev/awswire` (or similar)

Leave worlds, oracle, profiles, swarm, config, and corpus in a1s. Extract only
the smithy-faithful local AWS mock + error shaping + call accounting + the
mutation/patch engine.

- **API surface** (sketch):
  ```go
  // Fixtures the mock serves — a small, generic data model (not a1s's World).
  type Fixtures struct {
      Accounts []Account; Regions []string
      Schemas  []SchemaFixture
      Lists    []ListPage; Details []Detail
      LogEvents []LogEventFixture; TrailEvents []TrailEventFixture
      // ... SSM/Lambda/SSO fixtures, Errors []MockError, mutation shaping
  }
  func NewHandler(f Fixtures, opts ...Option) http.Handler // httptest-friendly
  func CheckCalls(expected []ExpectedCall, calls []CallRecord) CallReport
  func ApplyJSONPatch(properties, patchDocument string) (string, error)
  ```
  a1s's `World` keeps its rich shape and *adapts into* `Fixtures` (a thin
  mapping). The oracle, config materialization, profiles, and swarm stay in
  a1s entirely.
- **What a1s imports**: the mock handler + `CheckCalls` + `ApplyJSONPatch`.
  a1s keeps `Generate`/`Materialize`/`Oracle`/swarm; it just hands fixtures to
  the external mock.
- **Migration cost**: medium. The mock files are already cohesive and only
  touch `World` through small accessors (`firstRegion`, `firstAccount`,
  `scopeID`, the row finders) — those would move behind the `Fixtures` shape.
  The one real seam: `scopeID` ("mock-"+region) is an a1s convention baked into
  the mock's error matching and row writes; it becomes an opaque
  caller-supplied scope label. `ApplyJSONPatch` is already exported and shared
  with a1s's `mutate` tag-patch property test, so it must stay importable.
- **Maintenance burden**: medium-high but *bounded*. The smithy gate still
  applies, but only to the mock (which is where it already lives). This is the
  honest reusable core: "a local AWS endpoint that speaks the real wire
  protocols for CloudControl/CloudFormation/STS/SSO/Logs/CloudTrail/SSM/Lambda/
  account, with deterministic fixtures and fault injection."
- **Versioning coupling with `aws-sdk-go-v2`**: still present (this is the gate)
  but isolated to one module whose entire job is SDK fidelity, which is the
  right place for it.
- **Verdict**: the only code-extraction worth doing — *and only when a second
  consumer exists*. It carves at the natural seam (generic mock vs a1s
  world/oracle), keeps the maintenance tax where it belongs, and doesn't force
  the a1s-shaped pieces through a generalization they don't need.

### (c) Status quo + blog post / docs (the patterns travel, the code stays)

Keep `internal/testworld` exactly where it is. Publish the *ideas*: the
seeded-world + oracle integration pattern (`vt_swarm_test.go`), the smithy
fidelity gate discipline, and the swarm-feature-vector + trigger/suppressor
mining loop. The skill (`.agents/skills/testworld-mock/SKILL.md`) and
`docs/TESTING.md` already document the operational mechanics; a public writeup
generalizes the reasoning.

- **API surface**: none. Internal package stays internal.
- **What a1s imports**: unchanged.
- **Migration cost**: zero.
- **Maintenance burden**: zero beyond today.
- **Versioning coupling**: unchanged.
- **Verdict**: **do this now.** It captures essentially all of the *transferable
  value* (the patterns are the contribution; the code is a1s-fitted) at no cost
  and no ongoing commitment, and it surfaces whether anyone actually wants the
  code — which is the precondition for Shape (b).

---

## 3. Prior Art — What Niche Would This Fill?

The crowded part of this space is "local AWS." The differentiator here is **not**
local AWS — it's **deterministic seeded WORLDS + a generated oracle + swarm
feature vectors**. That combination has no obvious prior art.

- **moto** (Python): mocks AWS at the boto3/API level, keeps in-memory state,
  exercises real client code paths. The dominant unit-test tool. But: Python
  only, *you* set up the state, and there is no notion of a generated *oracle*
  ("here is exactly what a correct UI should display for this world"). Testworld
  generates both the fixtures *and* the expected answer.
- **LocalStack**: a full local cloud emulator (originally a wrapper around
  moto), Docker-based, integration-test oriented. Heavyweight; and notably,
  **LocalStack dropped its free Community Edition in early 2026**, which widens
  the gap for a lightweight OSS alternative. Still: it's an emulator, not a
  deterministic seeded-world + oracle generator.
- **aws-sdk-go-v2 middleware mocking** (the SDK's own recommendation): register
  middleware on the Initialize/Deserialize steps, or hide clients behind Go
  interfaces. This is per-test, per-operation, hand-stubbed. Testworld's mock
  instead speaks the *real wire protocols* through the *real generated
  deserializers* — which is what its `mock_test.go` round-trips prove, and what
  the middleware approach explicitly side-steps.
- **smocker**: a generic HTTP mock server. No AWS protocol/smithy awareness;
  you'd hand-author every response shape and forgo the fidelity gate.
- **gofakes3**: a faithful local S3 (and *only* S3). Proves there's appetite for
  per-service Go fakes; testworld covers the CloudControl/CloudFormation/SSO/
  streams surface instead, and adds seeded worlds + oracle on top.

**The unfilled niche**: *deterministic, seeded, hermetic AWS-shaped worlds that
come with their own oracle, served by a wire-faithful in-process mock, and
mineable via swarm feature vectors.* No tool does worlds+oracle+swarm. The
closest neighbors are moto (state you build yourself, no oracle) and gofakes3
(one service, no worlds). The catch: the worlds+oracle+swarm — the actual
differentiator — is the part most fused to a1s. The *generic* part (the mock)
overlaps the most-crowded neighborhood (moto/LocalStack/middleware). So the
defensible OSS contribution is the **pattern** (Shape c) far more than the
**package** (Shapes a/b).

---

## 4. Recommendation, Effort, Staged Path

### Recommendation

1. **Now (Shape c)**: write the swarm+oracle+fidelity-gate pattern up publicly.
   Highest value, zero risk, surfaces demand. ~1–2 days of writing, no code.
2. **If/when a real second consumer appears (Shape b)**: extract the mock layer
   only into a small `chucklehead-dev/awswire` module behind a generic
   `Fixtures` shape; a1s adapts its `World` into it and keeps worlds/oracle/
   swarm/config. ~1–2 weeks.
3. **Never speculatively (Shape a)**: do not extract the full framework without
   external pull. The maintenance tax (smithy gate × 11 services, forever) and
   the generalization refactor (oracle + config hooks) are unjustified for a
   single consumer.

### Effort estimates

| Option | Effort | Ongoing burden | When |
|---|---|---|---|
| (c) Blog/docs writeup | 1–2 days | none | now |
| (b) Mock-only module | 1–2 weeks (incl. `Fixtures` seam, corpus/CI, keep a1s green) | medium (SDK tracking) | on demand |
| (a) Full framework | 4–8+ weeks (oracle/config hooks, corpus story, repo, migration) | high (SDK + public API) | not recommended |

The (b) estimate assumes the mock carves cleanly at the `scopeID`/row-finder
seam (it largely does) and that `ApplyJSONPatch` stays importable by a1s's
`mutate` test. Add slack if the `cfn_schemas` corpus must ship with the module
(it should *not* — keep generation in a1s).

### Staged path that keeps a1s's suite green throughout

For Shape (b), when triggered:

1. Introduce a `Fixtures` value type *inside a1s* and a `World.toFixtures()`
   adapter; switch `NewMockHandler` to consume `Fixtures`. No behavior change —
   run `go test ./...` and the integration tier (`-tags integration`) green.
2. Move the mock files + `MockError` + `CheckCalls` + `ApplyJSONPatch` into an
   internal sub-package (`internal/testworld/awswire`) still inside a1s; fix
   imports; suite stays green. This proves the seam without a repo split.
3. Only then lift that sub-package into the external module, point a1s's
   `go.mod` at it, and delete the internal copy. Keep the
   `mock_test.go` fidelity round-trips *in the module* so the gate moves with
   the code. Re-run the full + integration + a sdk-mock Bombadil batch.

Each step is independently revertable and leaves the suite green; the repo
split is the last, smallest step.

### Decision points the maintainer owns

- **OSS commitment**: extracting code means public versioning + the SDK-tracking
  treadmill in perpetuity. Is there appetite to maintain a public module, or is
  the goal just to share the ideas? (If the latter — Shape c only.)
- **Scope**: mock-only (b) vs full framework (a). The analysis says mock-only is
  the only defensible code cut; confirm there's no desire to ship the
  worlds/oracle (which won't generalize cleanly).
- **Repo name + namespace**: the brief floats `chucklehead-dev/testworld`. Note
  that "testworld" names the *worlds* (the a1s-shaped part); if you extract the
  *mock* (Shape b), a mock-flavored name (`awswire`, `awsfaithful`,
  `awsmockwire`) is more honest about what travels.
- **`cfn_schemas` corpus story**: vendor it, download-script it, or embed a tiny
  curated sample? (Recommendation: keep corpus + generation in a1s; the module
  ships no corpus.)
- **The trigger**: define the precondition for moving from (c) to (b) — e.g.
  "a named second project asks to use it." Don't extract on spec.

---

## What additional input would change this analysis

The brief flags that the maintainer raised points to a different agent that may
not be reflected here. The following inputs would move the recommendation:

- **An already-identified second consumer.** If a concrete external project
  wants this, Shape (b) jumps from "on demand" to "now," and the effort/benefit
  flips positive.
- **Intent to ship the oracle/worlds, not just the mock.** If the maintainer
  specifically wants the *seeded-world + oracle* idea as the product (the true
  differentiator), then the generalization refactor of the oracle and
  config-materialization hooks becomes in-scope and Shape (a) needs a fuller
  costing — the current analysis deliberately scopes those out as a1s-only.
- **A target consumer that is NOT a TUI/browser.** The oracle is browse-shaped;
  a non-UI consumer would need a different oracle abstraction (or none), which
  changes what "generic" means here.
- **Appetite (or not) for the smithy-gate treadmill as a public obligation.**
  The whole cost/benefit hinges on who pays the SDK-tracking tax once it's
  public. A "no ongoing OSS maintenance" constraint settles this at Shape (c).
- **Whether the swarm miner is meant to travel.** It's coupled to the Bombadil
  TS PRNG twin; extracting the *technique* vs the *code* are different asks.

Absent those, the staged (c) → (b)-on-demand path above is the
lowest-regret recommendation.
