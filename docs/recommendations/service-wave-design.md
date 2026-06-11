# Service Wave Design

Design phase only. No implementation code is proposed for merge here; this
document specifies the architecture seam, the per-service feature designs, the
cross-service key map, and a staged implementation plan. It is written against
the architecture described in `docs/ARCHITECTURE.md` (the cluster / Host facade
pattern, the two-channel boundary) and the v1.1 machinery recorded in
`docs/recommendations/post-release.md` (the event-stream pane, the SSM sessions
ExecProcess handoff, peek crumbs, IAM policy pretty-printing).

> **Worktree note for reviewers.** This branch
> (`worktree-agent-a897082cdb2f0f6ee`, HEAD `16e0dc7`) descends from the public
> push lineage, where the screen/model code is the flat `cmd/a1s` tree and the
> `internal/app/*` clusters described in `docs/ARCHITECTURE.md` (and the
> `streams`/`sessions` clusters this design consumes) live on the
> contexts-carve / v1.1 lineage in the primary checkout. Every design here
> targets the **documented** architecture. Where a feature consumes machinery
> that is not yet present on this branch (stream pane, sessions handoff, peek
> crumbs, export engine, the data-driven fullscreen help), the dependency is
> called out explicitly and listed as a precondition in the implementation
> plan. This is a design that lands *on top of* the carved architecture, not a
> rewrite of the flat tree.

## Table of Contents

1. [Goals and non-goals](#1-goals-and-non-goals)
2. [The architecture seam: a service-extension registry](#2-the-architecture-seam-a-service-extension-registry)
   - 2.1 [Why a registry, and what it composes with](#21-why-a-registry-and-what-it-composes-with)
   - 2.2 [The `ServiceAction` descriptor](#22-the-serviceaction-descriptor)
   - 2.3 [How dispatch consumes it](#23-how-dispatch-consumes-it)
   - 2.4 [How header help and the data-driven fullscreen help consume it](#24-how-header-help-and-the-data-driven-fullscreen-help-consume-it)
   - 2.5 [Per-service packages: `internal/app/svc/<name>` and the Host discipline](#25-per-service-packages-internalappsvcname-and-the-host-discipline)
   - 2.6 [awsclient and testworld mock conventions per service](#26-awsclient-and-testworld-mock-conventions-per-service)
   - 2.7 [How read-only mode, stale guards, origin-scope clients, and spec modules compose](#27-how-read-only-mode-stale-guards-origin-scope-clients-and-spec-modules-compose)
3. [Shape-detector table (generalizing `internal/props` policy detection)](#3-shape-detector-table-generalizing-internalprops-policy-detection)
4. [Per-service feature designs](#4-per-service-feature-designs)
   - 4.1 [S3 prefix-aware browser](#41-s3-prefix-aware-browser)
   - 4.2 [Kinesis shard tailer](#42-kinesis-shard-tailer)
   - 4.3 [SQS bounded polling](#43-sqs-bounded-polling)
   - 4.4 [DynamoDB query-first viewer/editor](#44-dynamodb-query-first-viewereditor)
   - 4.5 [EKS kubeconfig + k9s handoff](#45-eks-kubeconfig--k9s-handoff)
   - 4.6 [Approved extras (brief designs)](#46-approved-extras-brief-designs)
5. [The cross-service key map](#5-the-cross-service-key-map)
6. [Staged implementation plan and suggested slices](#6-staged-implementation-plan-and-suggested-slices)
7. [Spec-module decision](#7-spec-module-decision)
8. [Open design forks (see clarification list)](#8-open-design-forks-see-clarification-list)

---

## 1. Goals and non-goals

**Goal.** Add a wave of AWS-service-specific surfaces (S3, Kinesis, SQS,
DynamoDB, EKS, plus approved extras) without (a) turning `cmd/a1s` dispatch into
a growing switch of per-service special cases, (b) breaking the capped,
compile-asserted Host facades that keep cluster boundaries honest, or (c)
diverging the spec from behaviour.

**The unifying observation.** Every service feature in this wave is a *row
action on a type-specific resource row* that opens a *cluster surface* and
reaches AWS through the *row's origin-scope client*. S3, Kinesis, SQS,
DynamoDB, EKS, SFN, SNS, ECS-exec, and Secrets all fit that sentence. That is
exactly the shape the existing copy-identifier (`Y`), SSM-session (`!`), and
event-stream-pane row actions already have. The wave's job is to make that
shape a *registered table entry* instead of a hand-written `case` in
`handleGlobalKeys` and a hand-written branch in three help functions.

**Non-goals.** No new global navigation model; no action menu (the
architecture's "explicit row actions" stance holds); no enhanced fan-out for
Kinesis; no tailing for SQS; no second Bubble Tea model per service (clusters
stay screen-struct + Host facade, never `tea.Model`).

---

## 2. The architecture seam: a service-extension registry

### 2.1 Why a registry, and what it composes with

Today, type-specific row behaviour is wired in three places that must be edited
in lockstep for every new action:

- **Dispatch.** `model_update.go:handleGlobalKeys` has a hardcoded `switch`
  over `m.keys.*`, gated by screen state (`screenResourceList` /
  `screenResourceDetail`). The SSM `!` action and the event-stream action are
  precedents already living here or in the list screen's key handler.
- **Header help.** `view_header.go:headerActions` reads
  `m.activeHelpLayout().Header` and formats `<key> desc` pairs; each screen's
  `helpLayout(m)` hand-builds the `Header []key.Binding` slice
  (`screen_resourcelist.go`).
- **Fullscreen help.** `keys.go:FullHelp()` returns a fixed `[][]key.Binding`
  grid; the data-driven section table (in flight on another branch) replaces
  that fixed grid with named sections.

Adding S3's `o`/`y`/`+`/upload, Kinesis's shard-table action, etc. by hand
multiplies edits across all three and re-introduces the per-screen switches the
registry pattern (`screenRegistry` / `overlayRegistry`) was built to kill. The
service-extension registry is the same move applied to *row actions*: one table
entry per `(type constraint, key, action factory, help section row)`, consumed
by dispatch, header help, and the fullscreen help's section table.

This registry does **not** replace `screenRegistry`/`overlayRegistry`; the
surfaces a service action opens are still registered there. It sits *in front*
of dispatch: it decides, for the current row and screen, which actions are
*available* and what command each produces. Surface registration stays where it
is.

### 2.2 The `ServiceAction` descriptor

A single descriptor type, owned by `cmd/a1s` (it references app concepts —
`*model`, `tea.Cmd`, the row reference — so it cannot live in an `internal`
package, exactly as the architecture says about `command/resource matching` and
`column projection` staying app-side):

```go
// ServiceAction is one registered, type-scoped row action. The registry is the
// single source consumed by dispatch (Factory), header help (HelpKey/Section),
// and the fullscreen help section table (Section). Adding a service feature is
// adding one entry plus its cluster package — never a new case in
// handleGlobalKeys or a new branch in three help functions.
type ServiceAction struct {
    // Key is the binding this action fires on. It reuses the rebindable keyMap
    // vocabulary where the action is semantically a common one (edit, save,
    // create, refresh); otherwise it is a literal char binding owned here.
    Key key.Binding

    // Applies reports whether the action is available for (row, screen, mode).
    // Type constraint lives here: typically typeName == "AWS::S3::Bucket", but
    // it is a predicate so multi-type and capability-detected actions (e.g.
    // "SSM-managed instance", "object vs prefix row") are expressible.
    Applies func(m *model, ctx ActionContext) bool

    // Factory builds the tea.Cmd that opens the service surface. It resolves
    // the per-service client app-side from ctx.OriginScope at open time
    // (origin-scope discipline), seeds the cluster Session, and returns the
    // open command. It is the ONLY place the cluster is constructed.
    Factory func(m *model, ctx ActionContext) tea.Cmd

    // Section is the fullscreen-help section this row belongs to (e.g.
    // "S3 objects", "DynamoDB"). HelpDesc overrides key.Help().Desc when the
    // help text must differ from the binding's own (rare).
    Section  string
    HelpDesc string

    // ReadOnly marks an action that mutates AWS. Suppressed (and shown dimmed
    // in help) when the active scope is read-only gated. Read actions leave it
    // false.
    ReadOnly bool
}

// ActionContext is the per-keystroke evaluation context, built on the Update
// goroutine (never read from a command goroutine), mirroring browse.Snapshot's
// staleness discipline.
type ActionContext struct {
    Screen      screen
    Overlay     overlayKind
    TypeName    string
    Row         resourceRef    // identifier + origin scope (existing type)
    OriginScope config.RegionScopeID
    MarkedCount int
    ReadOnly    bool
}
```

The registry itself is a flat slice (order = help display order within a
section), registered the same way `screenRegistry` is — one append per service
package `init()` or one literal assembled in `cmd/a1s`:

```go
var serviceActions []ServiceAction // appended by registerS3Actions(), etc.
```

### 2.3 How dispatch consumes it

`handleGlobalKeys` gains exactly one new clause, *after* the existing global and
browser-only switches, before the `return nil, false`:

```go
if cmd, handled := m.dispatchServiceAction(msg); handled {
    return cmd, true
}
```

`dispatchServiceAction` builds the `ActionContext` once, walks `serviceActions`,
and for the first entry whose `Applies(ctx)` is true **and** whose `Key` matches
the keypress, runs `Factory`. Read-only-gated `ReadOnly` actions are skipped
(returning `handled=false` so the key can fall through to a non-mutating
meaning, e.g. `e` = edit is suppressed but a future read meaning could match).
The text-entry-focus suppression already guarding `handleGlobalKeys` covers
these for free — service actions never fire mid-typing.

This is the whole dispatch change. No per-service `case`. New services append
entries; dispatch is closed for modification.

### 2.4 How header help and the data-driven fullscreen help consume it

**Header help.** Each browse/detail screen's `helpLayout(m)` already returns
`Header []key.Binding`. It gains a tail call:

```go
header = append(header, m.serviceActionBindings(ctx)...)
```

`serviceActionBindings` returns the `Key` of every `serviceAction` whose
`Applies(ctx)` is true, in registry order. `headerActions` already formats and
truncates to four rows, so over-full headers degrade gracefully (the brief's
"default columns agent-chosen" energy: show the most relevant, the rest live in
`?`).

**Fullscreen help (data-driven sections).** The in-flight branch replaces
`keys.FullHelp()`'s fixed grid with a section table. This design targets that
table's expected shape: a list of `HelpSection{ Title string; Bindings
[]key.Binding }`. The service registry contributes sections by grouping its
entries by `Section`:

```go
func serviceHelpSections(m *model, ctx ActionContext) []HelpSection {
    // group Applies(ctx)==true entries by Section, registry order within each,
    // sections in first-appearance order.
}
```

So a single `serviceActions` table feeds all three consumers. The contract the
service registry asks of the data-driven-help branch is minimal: *accept a
`[]HelpSection` from a provider function the root model owns.* If that branch
ships a different section struct name, only `serviceHelpSections`'s return type
changes — the registry is unaffected. This is the one cross-branch coupling and
it is named here so the help branch and this wave can agree on the section
struct in review (see clarification list, item C-1).

### 2.5 Per-service packages: `internal/app/svc/<name>` and the Host discipline

Each service feature is a cluster under `internal/app/svc/<name>`
(`svc/s3`, `svc/kinesis`, `svc/sqs`, `svc/dynamodb`, `svc/eks`, and the extras).
Each follows the **NEW-feature** cluster shape that `streams` and `sessions`
established (built to the carve conventions, not carved out):

- **`<svc>.Host`** is a *small, compile-asserted* facade carrying app-effect
  writes only. The `streams`/`sessions` precedent is three methods
  (`SetStatus`/`SetBusy`/`Close<Surface>Overlay`). The wave's services land in
  the same envelope:
  - read-only viewers (S3 object view, SQS peek, Secrets value-view, DynamoDB
    item detail) match the three-method shape exactly.
  - writers (S3 put/upload/delete, Kinesis produce, SQS send/redrive, DynamoDB
    put) add **at most** the mutate seam they genuinely need. Where the write
    is "open `$EDITOR`, confirm, submit," they should *reuse the mutate
    cluster's editor round-trip and confirm overlay through composition*
    rather than re-implementing — i.e. the service Host embeds or is handed the
    `mutate.Host` editor/confirm methods, exactly as `mutate.Host` embeds
    `browse.Host`. The leak alarm (facade method count) is the review signal:
    a service Host growing past ~5 methods means a seam is wrong.
- **`<svc>.Session`** is the single source for the cluster's
  construction-stable deps (the resolved per-service client or client factory,
  the `Keys`/`Styles` value copies via the `applyStyles` funnel, any service
  caches). Mutable deps obey the single-source rule; `Keys`/`Styles` are
  value-copied in.
- **Stale guards inside the package**, on the surface's own generation, exactly
  like `streams.Pane.Gen` and the sessions modal generation. A service surface
  is a function of its own life, not the browse target; the browse target
  cannot change beneath an open overlay. Async results arriving under a stale
  generation are dropped (and any live resource — a Kinesis tail poller, an S3
  multipart upload — is closed on arrival, mirroring streams' "live tail
  sessions arriving under a stale generation are closed on arrival").
- **The READ channel** (exported Component methods read by the shell:
  activity text, busy state, text-entry focus) carries shell reads; the Host
  never grows for a status tap. Boundary reviews watch both channels.

The surfaces a service opens register in `screenRegistry`/`overlayRegistry` and
get an ownership doc under `docs/screens/`, per the maintenance rules.

### 2.6 awsclient and testworld mock conventions per service

**Client construction.** `internal/awsclient` is where SDK-backed
implementations live; UI shaping stays in `cmd/a1s`. The wave adds, per service,
the *narrow interface(s)* the cluster needs plus a thin SDK-backed adapter,
matching the existing `ResourceLister`/`ResourceMutator`/`SchemaDescriber`
pattern (interface in `awsclient`, `CC*`/`CFN*` adapter structs wrapping the
generated `*service.Client`). Examples:

```go
// internal/awsclient — one interface per capability, SDK adapter alongside.
type S3ObjectLister  interface { ListObjects(ctx, bucket, prefix, token string) (S3Page, error) }
type S3ObjectReader  interface { HeadObject(...); GetObjectRange(...) }
type S3ObjectWriter  interface { PutObject(...); CreateMultipartUpload(...); ... }
type KinesisShardLister interface { ListShards(...) }
type KinesisRecordReader interface { GetShardIterator(...); GetRecords(...) }
type DynamoQueryRunner interface { Query(...); Scan(...); PutItem(...); DescribeTable(...) }
type SqsPoller        interface { ReceiveMessage(...); DeleteMessage(...); SendMessage(...) }
```

**Per-scope client wiring.** Clients are constructed app-side at action-open
time from the row's origin scope, exactly as `awsSession.ccClient()` lazily
builds and caches the CloudControl client keyed by `(creds, region)`. The wave
adds sibling lazy accessors (`s3Client()`, `kinesisClient()`, …) to
`awsSession`, each keyed the same way, so a row from one region is never
serviced through another region's client (origin-scope discipline). These never
leave `cmd/a1s`; the cluster receives the resolved interface, not the session.

**Mock conventions.** Each new operation lands in `internal/testworld`'s mock
under the **non-negotiable Smithy fidelity gate**:

- Route the operation in `mock.go` dispatch (or the restJson1 path table for
  JSON-protocol services like S3/DynamoDB), implement it against the generated
  world, and respect `MockError` matching (`Times: N` transient errors count as
  Matched).
- Response shapes derive from the generated aws-sdk-go-v2 Output structs and
  `types` enums — never invented fields. Every modeled operation round-trips
  through the **real generated SDK client** in `mock_test.go`; that round-trip
  is the wire-fidelity proof. Where direct marshalling lies (S3 XML, DynamoDB
  AttributeValue JSON, epoch timestamps), build explicit maps but derive each
  key from the generated type and document the divergence.
- The world gains service-shaped fixtures: buckets+objects+prefixes, streams+
  shards+records, queues+messages, tables+items+key-schema, clusters. Each
  carries Oracle entries (the canonical identifiers/columns/keys) so
  integration tests assert against the oracle, not rendered frames. Prefer the
  `cmd/a1s` oracle/integration pattern (real `tea.Program` + real SDK clients
  via endpoint env → httptest mock + final-model-state assertions) for
  data-correctness questions.

These are **live-tier-only** where the operation is not safely mockable or is
inherently interactive: EKS `update-kubeconfig` + `k9s` ExecProcess and ECS
exec are validated through live smoke tests / cost-isolated terraform fixtures
(the SSM-fixture precedent: `terraform/live-ssm-fixture/`), never the default
mock lane. Each feature section below names its live-tier-only parts.

### 2.7 How read-only mode, stale guards, origin-scope clients, and spec modules compose

- **Read-only mode.** The `ServiceAction.ReadOnly` flag is the single gate.
  `dispatchServiceAction` skips `ReadOnly` actions when the active scope is
  read-only; `serviceActionBindings`/`serviceHelpSections` render them dimmed
  (the help bubble already skips disabled bindings, so a disabled binding is
  the mechanism). Consume/delete/produce/redrive/put/upload all carry
  `ReadOnly: true`; view/peek/list/query carry false. Secrets value-view is
  read but **confirm-gated and read-only-gated** (maintainer decision) — modeled
  as a non-`ReadOnly` action that nonetheless routes through the confirm
  overlay (gating ≠ mutation).
- **Stale guards.** Each cluster owns a surface generation bumped on
  open/refresh/close (and on per-feature axis changes: Kinesis iterator-type,
  S3 prefix drill, DynamoDB query re-run, SQS poll restart). The discriminator
  rides every async message; handlers drop mismatches and close live resources.
  This is the `streams.Pane.Gen` recipe, applied per service.
- **Origin-scope clients.** §2.6. The client is resolved from
  `ctx.OriginScope` in the `Factory`, never from the active target. Group views
  service a row through its own region's client.
- **Spec modules.** §7. The behaviour each cluster adds is specified as Allium
  surfaces/rules/invariants in `specs/drafts/`, consistent with `a1s.allium`'s
  style, validated with `allium check`.

---

## 3. Shape-detector table (generalizing `internal/props` policy detection)

`internal/props/policy.go` today special-cases IAM policy documents: a
conservative, render-time, export-faithful transform that expands a
URL-encoded/minified JSON string into a nested YAML block **only** for the
detail/peek views, never reshaping the cached JSON that edit/export/peek-chain
consume. The wave generalizes this single detector into a **table of shape
detectors**, preserving every invariant:

```go
// internal/props — a detector reports whether a string leaf is a known
// embedded document and returns the decoded value for render-time expansion.
// Export/edit/peek-chain NEVER see the expansion: the same invariant as the
// existing policy detector.
type ShapeDetector struct {
    Name   string                  // "policy", "sfn-definition", "event-pattern", "dashboard-body"
    Detect func(s string) (any, bool)
}

var shapeDetectors = []ShapeDetector{
    {Name: "policy",        Detect: detectPolicyDocument},   // existing: object with "Statement"
    {Name: "sfn-definition",Detect: detectStatesDefinition}, // object with "States" (+ optional "StartAt")
    {Name: "event-pattern", Detect: detectEventPattern},     // EventBridge pattern: "source"/"detail-type"/"detail" shape
    {Name: "dashboard-body",Detect: detectDashboardBody},    // CloudWatch dashboard: object with "widgets"
}
```

`expandPolicyStrings` becomes `expandKnownShapes`: it walks the decoded value
and, at each string leaf, tries each detector in order; the first match's
decoded document replaces the leaf and is **not** walked again (the existing
"rendered block must mirror the parsed source exactly" rule). The match rule
stays conservative per detector (full JSON parse after optional
URL-decode; case-sensitive discriminator key per the relevant grammar). The
three new detectors:

- **States = SFN definition** — object with a `States` member (and typically
  `StartAt`). Render-time pretty-print only.
- **EventPattern** — EventBridge event pattern; discriminated by the
  characteristic top-level keys (`source` / `detail-type` / `detail`) per the
  EventBridge grammar. Conservative: require at least one and full JSON parse.
- **DashboardBody** — CloudWatch dashboard body; object with a `widgets` array.

**Invariant preserved (non-negotiable):** render-time only; export-faithful.
The raw Properties JSON the fetch cache holds — what edit seeds, exports, and
peek chaining consume — is never reshaped. This is exactly the property
`internal/props/policy.go`'s doc comment promises, now table-driven and
covered by the existing props corpus/property tests extended with one fixture
per detector.

---

## 4. Per-service feature designs

Each section gives: flow, states, keys, error surfaces, mock strategy, and
what is live-tier-only. All keys are summarized in §5.

### 4.1 S3 prefix-aware browser

**Entry.** `AWS::S3::Bucket` row → `enter` opens the **S3 object browser**
surface for that bucket, scoped to prefix `""`. This reuses the browse list
machinery's pagination model (page tokens, detail-window fill) over
`ListObjectsV2` with `Delimiter="/"`.

**Drill-down + breadcrumbs.** `CommonPrefixes` render as folder rows (trailing
`/`, pinned above object rows); `enter` on a folder appends the prefix segment
and re-lists; breadcrumb semantics match peek crumbs (a crumb stack of prefix
segments; `esc`/Back pops one segment, then closes the surface at root). The
header breadcrumb shows `bucket › a › b ›`.

**Columns.** Default agent-chosen: `Key` (relative to current prefix), `Size`,
`LastModified`, `StorageClass`. Picker extras come from `HeadObject` metadata
(detail-backed, exactly like tag columns are detail-backed): `ETag`,
`ContentType`, `ServerSideEncryption`, user metadata `x-amz-meta-*`. The column
picker (`screen_columns.go`) is reused; detail-backed columns trigger a
`HeadObject` per visible row through the fetch pool's detail lane with
origin-scope rate keys.

**Row actions.**
- `y` — props/metadata detail (`HeadObject` + the object's own listing fields),
  rendered through props display (read).
- `o` — **open object for viewing.** Size guard (configurable cap, default a few
  MB — refuse + status above it); content-type sniff (HeadObject ContentType +
  a magic-byte sniff of the first bytes); text/JSON rendered through the props
  display path (JSON gets the shape-detector treatment); binary gets a hex head
  dump of the first N bytes. Read; opens a read-only viewer surface
  (three-method Host).
- `ctrl+s` — **export**, reusing the export machinery. Single object selected:
  path+filename prompt (the `save-export` form), where the **typed filename
  wins** over the object's own name. Multiple marked: folder-only selection via
  the bubbles **filepicker in directory mode**, writing each object under its
  original name. (Filepicker directory mode is a new component need — see
  §6 slice 1.)
- `+` — **new object via `$EDITOR`**, then prompt for the key. The editor has
  key-precedent priority: if the edited buffer's first line / a sentinel
  declares a key, it pre-fills the key prompt. Reuses the mutate editor
  round-trip; `PutObject` on confirm. Write (`ReadOnly`).
- **Upload** — a **new dedicated hotkey shared by all future upload-capable
  modes.** Proposed key: **`U`** (uppercase; `u` is unbound today, but uppercase
  reads as "upload" and leaves lowercase free; see clarification C-2). Opens the
  bubbles filepicker (file mode) to choose a local file; multipart upload for
  large files (`CreateMultipartUpload`/`UploadPart`/`Complete`). Write.
- `Y` — **presigned-URL copy** (the `Y`-sibling to copy-identifier): generate a
  presigned GET URL for the selected object and copy to clipboard via OSC 52.
  Read-ish (creates no AWS state; uses the origin-scope signer).
- Delete-marked — via the batch engine (the same `model_delete_batch.go`
  machinery), `DeleteObjects`. Write.
- Prefix-scoped **filter** — `/` filters within the current prefix listing
  (client-side over loaded rows, consistent with resource-list filter).

**States.** `browsing(prefix)` → `viewing(object)` (modal) → back to browsing;
`editing/uploading` route through editor/filepicker then confirm; `exporting`
routes through save-export/filepicker. Surface generation bumps on
open/prefix-drill/refresh/close.

**Error surfaces.** AccessDenied on a bucket/prefix → error modal naming
bucket+prefix+scope (the ResourceBrowser modal convention). Object-too-large →
status line, not modal. Multipart failure → abort the upload, error modal.

**Mock strategy.** S3 is restJson1/XML — route `ListObjectsV2`, `HeadObject`,
`GetObject` (with Range), `PutObject`, `DeleteObjects`,
`CreateMultipartUpload`/`UploadPart`/`CompleteMultipartUpload` in the mock,
deriving keys from generated types, round-tripped in `mock_test.go`. World
gains buckets with nested-prefix object trees + Oracle. Presigned-URL
generation is client-side signing — unit-testable without the mock.

**Live-tier-only.** Presigned-URL *fetch* correctness (that the URL actually
GETs) and very-large multipart upload timing are live smoke tests.

### 4.2 Kinesis shard tailer

**Entry.** `AWS::Kinesis::Stream` row → hotkey opens the **shard table**
(`ListShards`). Proposed entry key: **`enter`** opens the shard table (a stream
row's natural drill-down), consistent with S3 bucket `enter`.

**Shard table → tail.** Mark/select shards; a tail action feeds
`GetShardIterator` + polled `GetRecords` into the **stream pane machinery**
(the `streams` cluster's pane). Records render as `timestamp / partitionKey /
body-summary`. Offsets are **locally managed** (sequence numbers per shard).
Iterator type is selectable: **`LATEST` default**, with `TRIM_HORIZON`,
`AT_TIMESTAMP`, `AT/AFTER_SEQUENCE_NUMBER` choosable via a small form
(reuses the form component).

**Record actions (in pane).**
- open record in `$EDITOR` (editor round-trip, read).
- decode body — a hotkey that **optimistically** decodes the body as
  JSON/plaintext and renders through props (shape-detectors apply to JSON).
- produce — `PutRecord` via `$EDITOR` or local file (the invoke-flow
  precedent), with a partition-key prompt. Write (`ReadOnly`).

**States.** `shard-table` → `tailing(shards, iterator-type)` (pane) →
record-open / produce. Pane generation (the existing `streams.Pane.Gen`) guards
the poll loop; tail pollers under a stale generation are closed on arrival.

**Error surfaces.** Per-shard `GetRecords` throttle (`ProvisionedThroughput
ExceededException`) → back off the poll, status badge, don't modal. Expired
iterator → re-acquire via `GetShardIterator`. Produce failure → error modal.

**Mock strategy.** Route `ListShards`, `GetShardIterator`, `GetRecords`,
`PutRecord` against a world stream with deterministic shards and record series
(seeded), Smithy-gated. The poll loop is testable by advancing the world clock.

**Live-tier-only.** Real continuous-tail latency and throttle behaviour.

**No enhanced fan-out** (maintainer decision): polling only.

### 4.3 SQS bounded polling

**Entry.** `AWS::SQS::Queue` row → hotkey opens the **SQS poll** surface.
**No tailing** (maintainer decision): bounded polling only.

**Peek vs consume semantics (designed explicitly).** SQS has no non-destructive
"peek without side effects": `ReceiveMessage` starts a *visibility timeout*
during which the message is hidden from other consumers.

- **Peek (default, read-only gate satisfied).** `ReceiveMessage` with the
  *minimum* visibility timeout the API allows that still lets us display the
  message, and **never** `DeleteMessage`. The message reappears after the
  timeout. The surface documents this side effect inline ("peeked N messages;
  they are invisible to other consumers for Ts"). This is the read path.
- **Consume (write, confirm-gated).** Display, then on explicit confirm,
  `DeleteMessage`. Behind the confirm overlay; `ReadOnly: true`; suppressed in
  read-only mode.
- **Poll form.** A form modal collects N: "receive ONE message" or "poll for N
  seconds / N messages" (whichever first). Long-poll `WaitTimeSeconds` honored.

**FIFO nuances (documented).** For FIFO queues, message-group ordering means
peeking holds the group's head invisible; the surface notes that peeking a FIFO
queue blocks that message group until the visibility timeout elapses, and
consume must preserve receipt-handle/`MessageGroupId` semantics. Dedup IDs are
displayed, not synthesized.

**Extras.**
- produce — `SendMessage` via `$EDITOR` or form (body + attributes); for FIFO,
  prompt `MessageGroupId` (+ optional dedup id). Write.
- DLQ redrive — `StartMessageMoveTask` from a DLQ back to its source. Write,
  confirm-gated.

**States.** `idle` → `polling(N)` → `displaying(messages)` →
`consume-confirm` / `done`. Surface generation guards the poll.

**Error surfaces.** Receive failure → error modal. Consume partial-failure →
per-message status. Redrive ineligibility → status.

**Mock strategy.** Route `ReceiveMessage`, `DeleteMessage`, `SendMessage`,
`StartMessageMoveTask` against a world queue with seeded messages + visibility
bookkeeping (the mock models the timeout as world state), Smithy-gated.

**Live-tier-only.** Real visibility-timeout reappearance timing; FIFO
group-blocking; redrive task progress.

### 4.4 DynamoDB query-first viewer/editor

**Entry.** `AWS::DynamoDB::Table` row → hotkey opens the **query form** for that
table. `DescribeTable` resolves the key schema + GSIs first (cached per table in
the cluster Session).

**Query-first UX.** A form: PK value (required) + optional SK condition
(`=`, `begins_with`, `between`, `<`, `>`, …) + GSI selection (dropdown of
table + GSIs, switching the key fields to the chosen index's schema). `Query`
runs; results render in the browse list machinery.

**Scan fallback (explicit).** A separate action runs `Scan`, **1-page-capped**
with a **load-more** action and a **cost warning** (Scan reads the whole table).
The warning is a confirm before the first scan page.

**Columns.** Key-schema-aware: PK and SK columns are **pinned**; remaining item
attributes fill picker-selectable columns. (Items are schemaless beyond keys, so
the column set is the union of attributes seen across loaded items, like sparse
CloudControl rows.)

**Row actions.**
- `y` — item JSON detail (the item rendered as JSON, shape-detectors apply).
- `e` (edit) — `$EDITOR` → diff/confirm → `PutItem` (the mutate pattern: load
  fresh item, edit, unified diff, confirm, write). Write.
- `+` (create) — same flow seeded with an empty item skeleton (key attributes
  prompted). Write. (Item create is explicitly in scope.)

**States.** `query-form` → `results` → `item-detail` / `editing` / `creating`;
`scan-warning` → `scanning(page)` → `load-more`. Generation bumps on
query-run / scan / refresh.

**Error surfaces.** `ValidationException` (bad key condition) → inline form
error (screen-local err, not modal). `ProvisionedThroughputExceeded` → status +
back off. Conditional `PutItem` failure → error modal with the reason.

**Mock strategy.** Route `DescribeTable`, `Query`, `Scan`, `PutItem` against a
world table with key schema + GSIs + items (AttributeValue JSON derived from
generated types — the documented-divergence map case), Smithy-gated. Oracle
carries the table's key schema and canonical item set.

**Live-tier-only.** GSI eventual consistency; large-table scan paging cost.

### 4.5 EKS kubeconfig + k9s handoff

**Entry.** `AWS::EKS::Cluster` row → hotkey runs `eks update-kubeconfig`-
equivalent (`DescribeCluster` → write a kubeconfig) into a **temp kubeconfig**
(never the user's `~/.kube/config`), then `tea.ExecProcess` launches **`k9s`**
with `KUBECONFIG` pointed at the temp file. This is the **sessions handoff
pattern** (`sessions` cluster): build argv, hand the terminal to the child,
match the exit message by the handoff's id, clean up the temp file on exit.

**Degrade.** If `k9s` is not on `PATH`, degrade with an install hint (the
`session-manager-plugin` missing-binary precedent). If `DescribeCluster` denies,
error modal.

**States.** `preparing(kubeconfig)` → `handoff(k9s)` → `exited(cleanup)`. The
modal closes before the terminal handoff (the sessions generation has already
moved; the exit matches the live handoff id, per the documented stale-guard
exception).

**Mock strategy.** `DescribeCluster` is mockable (cluster endpoint/CA/auth);
the kubeconfig-writing is unit-testable. The **`k9s` ExecProcess is
live-tier-only** (interactive child process) — validated by a live smoke test
with an install-hint path for the missing-binary case.

**Live-tier-only.** The entire handoff and `k9s` interaction.

### 4.6 Approved extras (brief designs)

- **Step Functions** — `AWS::StepFunctions::StateMachine` row →
  executions-as-stream-source (the stream-source interface, like the
  post-release CloudTrail/Alarms sources): `ListExecutions` /
  `GetExecutionHistory` events into the pane. Start-execution via the
  invoke-flow pattern (`$EDITOR` input JSON + `StartExecution`). The SFN
  *definition* (the `States` document) gets shape-detector pretty-printing in
  detail (§3). Write actions read-only-gated.
- **SNS publish** — `AWS::SNS::Topic` row → publish via `$EDITOR`/form
  (message + subject + attributes), `Publish`. Write, confirm-gated.
- **ECS exec** — `AWS::ECS::Task`/service row → `ssm:StartSession`-backed
  `ecs:ExecuteCommand` handoff, **reusing the sessions cluster** (same
  ExecProcess machinery, AWS-CLI-shaped argv). Live-tier-only; read-only-gated.
- **Secrets Manager value-view** — `AWS::SecretsManager::Secret` row →
  `GetSecretValue` behind a **confirm** and **read-only-gated** (maintainer
  decision: a read that reveals sensitive material is gated like a write). The
  value renders through the props display (shape-detectors apply to JSON
  secrets) but is **never** written to export/clipboard without a second
  explicit action. Mockable under the Smithy gate with a synthetic secret.

---

## 5. The cross-service key map

Policy applied (maintainer-locked): service-specific actions **reuse** hotkeys
for semantically similar activity; type-modal conflicts between services are
fine (a key means different things on an S3 bucket vs a DynamoDB table because
only one type's actions are ever live at once); **overriding a common/global
hotkey** for a semantically-similar operation is allowed but each such override
is on the clarification list for sign-off.

Legend: **(global)** = reuses an existing rebindable/global binding;
**(reused)** = reuses a common verb key across services for a similar action;
**(new)** = a new literal binding owned by the service registry;
**(override)** = overrides a global hotkey's meaning in this type-modal context
(→ clarification list).

| Key | Surface / context | Meaning | Class | Read/Write |
|-----|-------------------|---------|-------|------------|
| `enter` | S3 bucket / Kinesis stream / DynamoDB table rows | drill in (object browser / shard table / query form) | (global: select) | read |
| `enter` | S3 folder row | descend prefix | (reused: select) | read |
| `esc` | any service surface / S3 prefix | back / pop crumb | (global: back) | read |
| `/` | S3 object browser, query results | filter within listing | (global: filter) | read |
| `y` | S3 object, DynamoDB item, Kinesis record props | props/metadata/JSON detail | (reused: YAML/detail) | read |
| `o` | S3 object | open object for viewing | (new) | read |
| `Y` | S3 object | copy presigned URL | (reused: copy-identifier sibling) | read |
| `Y` | (existing) any row | copy identifier | (global) | read |
| `ctrl+s` | S3 objects | export (single prompt / marked folder-mode) | (global: save) | read |
| `+` | S3 object browser | new object via `$EDITOR` then key prompt | (global: create) | **write** |
| `+` | DynamoDB results | create item via `$EDITOR` | (global: create) | **write** |
| `U` | S3 object browser (+ all future upload modes) | upload local file (multipart) | (new, shared) | **write** |
| `e` | DynamoDB item | edit item via `$EDITOR` → diff → PutItem | (global: edit) | **write** |
| `ctrl+d` | S3 marked objects | delete-marked (batch engine) | (global: delete) | **write** |
| `space` / `ctrl+space` / `ctrl+\` | S3 objects, shard table | mark / range / clear | (global) | read |
| `enter` then iterator form | Kinesis shard table | select shards, choose iterator type, tail | (reused: select) | read |
| `p` | Kinesis pane / SQS / SNS / SFN | produce / send / publish / start-execution | (new, reused across produce-like) | **write** |
| `d` | Kinesis record | decode body optimistically (JSON/plaintext) | (new) | read |
| `enter` | SQS queue row | open poll surface | (global: select) | read |
| (poll form) | SQS | receive one / poll N sec / N msgs | (form) | read (peek) |
| `x` | SQS displayed message | consume (delete) — confirm-gated | (new) | **write** |
| `r` | SQS DLQ | redrive to source — confirm-gated | (reused: rare) | **write** |
| `enter` | EKS cluster row | kubeconfig + k9s handoff | (global: select) | read* |
| `enter` | Secrets row | reveal value — confirm + read-only-gated | (global: select) | read (gated) |
| `enter` | SFN state machine row | executions stream source | (global: select) | read |
| `!` | (existing) SSM-managed instance | SSM session | (global, v1.1) | read* |

Notes:
- `enter` as "drill into the type's primary surface" is the spine: it is the
  resource row's natural select, and only one type's surface is ever live, so
  there is no cross-service `enter` conflict. This is **not** an override — it
  refines `select` for the active type, exactly like `enter` already opens
  detail on a generic row.
- The genuine **overrides** that need sign-off are the *common-verb* reuses
  where the service meaning differs enough from the global meaning to warrant a
  maintainer nod: `o` (new char, not an override — listed for completeness),
  `U` (new shared upload key — needs the *blessing of the shared key choice*),
  `p`/`d`/`x`/`r` (new literals). The only true global-hotkey override candidates
  are: **none of `+`/`e`/`ctrl+s`/`ctrl+d`** (these reuse the global create/
  edit/save/delete for semantically identical create/edit/export/delete on the
  service's own objects — same meaning, no override), and **`Y`** for S3
  presigned-URL, which *extends* copy-identifier's "copy something about this
  row to clipboard" meaning to "copy a presigned URL." That `Y` reuse is the
  one common-hotkey semantic extension flagged for sign-off (C-3).

---

## 6. Staged implementation plan and suggested slices

Preconditions (must exist on the integration branch before these slices —
present on the v1.1/contexts-carve lineage, not on this branch): the
`internal/app/{browse,mutate,streams,sessions}` clusters, the export engine, the
peek crumb stack, and the data-driven fullscreen help section table.

**Slice 0 — the seam (no service yet).** Land `ServiceAction` /
`ActionContext` / `serviceActions` registry, `dispatchServiceAction`, the
`helpLayout`/section-table tails, and `serviceHelpSections`. Port the *existing*
`!` SSM action and `Y` copy-identifier into the registry as the first two
entries — proving the seam against shipped behaviour with zero new surface.
Tests: dispatch routes to a fake registered action; help renders the section;
read-only suppresses a `ReadOnly` fake. **This slice is the keystone; nothing
else merges before it.**

**Slice 1 — shared infra the services need.**
(a) bubbles **filepicker** component wrapper in `internal/tui` (file mode + the
maintainer-required **directory mode** for S3 marked export). (b) the
**shape-detector table** in `internal/props` (§3) with the three new detectors +
corpus fixtures. (c) the per-service `awsSession` lazy client accessors +
`internal/awsclient` interfaces+adapters (no surfaces yet). Each is independently
testable and unblocks multiple services.

**Slice 2 — S3 object browser** (`svc/s3`). Highest reuse-of-existing-machinery
(pagination, columns, export, batch-delete, editor, props) and highest user
value; exercises the filepicker and shape-detectors from slice 1. Read path
(browse/drill/`y`/`o`) first, then write path (`+`/`U`/delete/presigned),
then export.

**Slice 3 — DynamoDB viewer/editor** (`svc/dynamodb`). Reuses browse list +
mutate editor/diff/confirm; adds the query form + key-schema columns. Query path
first, scan fallback second, edit/create third.

**Slice 4 — Kinesis shard tailer** (`svc/kinesis`). Depends on the `streams`
pane. Shard table + tail (read) first; produce + decode second.

**Slice 5 — SQS bounded polling** (`svc/sqs`). Independent of streams. Peek
(read) first; consume/produce/redrive (write) second.

**Slice 6 — EKS handoff** (`svc/eks`). Depends on the `sessions` ExecProcess
machinery; live-tier-validated. Smallest surface, mostly handoff plumbing.

**Slice 7 — extras** (`svc/sfn`, `svc/sns`, `svc/ecsexec`, `svc/secrets`).
SFN and ECS-exec depend on streams and sessions respectively; SNS and Secrets
are standalone. Land opportunistically; each is one small cluster + one or two
registry entries.

**Suggested assignment shape (parallel-safe).** Slices 2–7 each touch a
disjoint `internal/app/svc/<name>` package + `internal/awsclient` additions +
`internal/testworld` fixtures + one `specs/drafts/*.allium` module + one
`docs/screens/*` doc, and append to the shared `serviceActions` registry. The
only shared-file contention is the registry append and the `awsSession` client
accessors — keep those as small, append-only edits per slice to minimize merge
conflicts (the agent-orchestration file-fencing discipline applies). Slice 0 and
slice 1 are sequential and gate everything; slices 2–7 can run in parallel
agents once 0+1 land.

---

## 7. Spec-module decision

**Decision: per-service spec modules in `specs/drafts/`, each a self-contained
`.allium` file, validated as a directory check set. Do NOT split shared types
into a `use`-imported base for these drafts.**

**Why, grounded in tested allium 3.2.3 behaviour:**

- `use "path"` **is** valid grammar (it appears in the accepted-declaration
  list and parses without a syntax error). When the referenced file is in the
  same check set (e.g. both passed, or both under a directory passed to
  `allium check <dir>`), the `allium.use.unresolvedPath` warning disappears — so
  `use` does establish a multi-file module/check-set relationship.
- **BUT** `use` in this version does **not** import symbols across files: a type
  referenced in file B but declared only in file A's `use`-target still errors
  with `Type reference 'X' is not declared locally or imported.` The
  named-import forms (`use … as`, `use { X } from …`, `use … exposing (…)`) are
  **not** accepted grammar (they produce parse errors). So `use` is a
  module-membership/cross-reference hint, not a symbol-import mechanism in 3.2.3.

Consequence: a `use`-based per-service module would have to **redeclare every
shared type** it touches (`Operator`, `RegionScope`, `Resource`, `ResourceType`,
…) in each file, or those references would error. That duplication is worse than
the alternatives:

- A single appended block in `a1s.allium` would couple all five services into
  one giant file and (per the brief) we must not modify `a1s.allium` anyway.
- Self-contained per-service draft files, each declaring the *minimal* external
  entities + values they reference (mirroring `a1s.allium`'s own
  `external entity` declarations) and checked independently, keep each draft
  reviewable in isolation, let `allium check specs/drafts/<file>` pass on its
  own, and avoid the cross-file symbol gap entirely. Each draft re-declares only
  the handful of shared externals it needs (the same `Operator`/`RegionScope`/
  `Resource` shapes), clearly marked as "mirrors a1s.allium" — the small,
  honest duplication the tool's current `use` semantics force.

When a future allium version adds real symbol import (or if the maintainer
wants it now), these drafts collapse trivially into a `use "a1s.allium"` base —
the per-file external re-declarations are the only thing to delete. This is
called out as fork C-4 so the maintainer can choose to wait for import support.

Each draft is checked with `allium check specs/drafts/<file>.allium` (and the
whole dir with `allium check specs/drafts`); drafts are clearly marked
`-- DRAFT: service wave, not part of specs/a1s.allium` at the top.

---

## 8. Open design forks (see clarification list)

The full clarification list lives in
`docs/recommendations/service-wave-clarifications.md`. Summary of what needs a
maintainer decision: the data-driven-help section struct contract (C-1), the
shared **upload key** choice `U` (C-2), the `Y` presigned-URL semantic extension
of copy-identifier (C-3), the spec-module `use`-import deferral (C-4), the S3
object-open size cap default (C-5), and the SQS peek visibility-timeout value
(C-6).
