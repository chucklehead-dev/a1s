# Recent-Features Refactor Plan (2026-06-12)

Planning-only audit of the four feature commits landed 2026-06-11 (produce
unification `82a5e8c`, log-group jumping `5301707`, breadcrumb ordering
`6325f0e`, hotkey docs `bfcc620`), plus refactor recommendations and scoping
for the five requested features. Evidence gathered with WaveScope
(importance/entropy/heatmap) and Chiasmus (call-graph hubs/communities),
validated against source. No code was changed.

Method notes: WaveScope directory scans flag `cmd/a1s/registry.go` (top
coefficient ~5.04) and `cmd/a1s/loaders_iface.go` (~4.74) as the structural
hotspots in the composition root, and `internal/app/contexts/modes.go` (~7.06,
the highest in `internal/app`) as the hottest carved file. Chiasmus
communities over the produce/help/dispatch file set isolate one cluster that
is exactly the duplicated editor-close machinery (`handleEditorWorkflowClosed`,
`handleKinesisProduceEditorClosed`, `handleSFNStartEditorClosed`,
`stripProduceComments`, `stripSFNComments`, `stripCommentLines`) and another
that is the per-scope client-resolver sprawl (`*ForScope` + `dispatch*` +
`open*`). Both clusters are confirmed below with file:line evidence.

---

## 1. Tech-debt audit of the recent work

Ranked by severity. F1 and F2 are behavior bugs, not just debt.

### F1 — BUG: '+' produce is shadowed by Create on the resource list; the SNS publish entry is dead code

`keys.Map.Produce` and `keys.Map.Create` both default to `+`
(`internal/app/keys/keys.go:104-107`, `:167-170`). The design intent
(commit `82a5e8c`, and the comment on the SNS registry entry at
`cmd/a1s/model_service_actions.go:185-191`) is that the type-gated produce
entry "intercepts '+' before the screen's Create handler". The dispatch does
the opposite:

- `handleBrowserKeys` (`cmd/a1s/model_keys.go:32-37`) matches
  `Keys.Create` in an explicit `case` and returns
  `handleMutationEntryKeys(msg)` — which opens CloudControl create on the
  list screen (`model_keys.go:66-74`).
- `dispatchServiceAction` only runs in the `default:` branch
  (`model_keys.go:44-53`), which `+` never reaches.

Net effect: on an `AWS::SNS::Topic` row, `+` opens **create topic**, never
the publish surface. The registry entry at
`model_service_actions.go:184-197` is unreachable from the list and detail
screens. The produce paths that do work all have their own interception
outside `handleBrowserKeys`: the Kinesis/SFN stream panes
(`cmd/a1s/streams_host.go:34-66`), the S3 browser (`handleS3BrowserKeys`
runs before `handleBrowserKeys`, `model_update.go:404-408`), the SQS modal
and DynamoDB results (in-modal literals, below).

No test catches this: `TestProduceSharesPlusWithCreate`
(`internal/app/keys/keys_test.go:119-140`) only asserts binding values and
independent rebind, and `cmd/a1s/service_actions_test.go` only checks help
section counts. There is no dispatch-order test for `+` on a topic row.

### F2 — BUG: SQS produce/consume/redrive are not read-only gated

The registry factory comment claims the gate lives inside the modal:
`model_service_actions.go:320-326` ("Read-only-gated for the consume/
produce/redrive actions inside the modal"). It does not exist:

- `internal/app/svc/sqs` has zero references to read-only state; its `Host`
  (`internal/app/svc/sqs/host.go`) is SetStatus/SetBusy/CloseSQSOverlay/
  ShowSQSError only.
- `openProduce` (`screen_poll_update.go:95-111`), consume and redrive
  confirms (`screen_poll_update.go:64-93`) fire `SendMessage` /
  `DeleteMessage` / `StartMessageMoveTask` with no gate.
- Every other write surface gates: kinesis (`kinesis_produce.go:79`), SFN
  (`model_sfn.go:81`), S3 (`model_s3_write.go:53,107`), SNS
  (`model_sns.go:76`), DynamoDB (`cmd/a1s/dynamodb_host.go:117-127`),
  session/invoke (`model_service_actions.go:289,301`).

So `--read-only` mode can mutate queues (receiveCount increments, message
deletion, DLQ redrive). This contradicts the registry entry's
`ReadOnly: true` marker, which currently only dims help.

### F3 — Duplicated `$EDITOR` produce flows (6 live variants + the mutate original)

Eight production call sites of `editbuf.WriteTempFile`, each wrapped in its
own hand-rolled state machine and `EditorClosedMsg` variant, all routed
through `model_update.go`'s type switch (lines 116, 165, 187, 201, 211,
214, 227 plus `model_s3_write.go:187`):

| Flow | Location | Stale guard | Comment strip | Temp cleanup |
|---|---|---|---|---|
| mutate create/edit | `internal/app/mutate/editor.go:21-51` (`editorCloseWorkflow`) | path | `stripCommentLines` (mutate) | yes |
| Lambda invoke | `internal/app/invoke/screen_modal.go` | path | — | yes (`:287`) |
| Kinesis produce | `cmd/a1s/kinesis_produce.go:33-223` | path+gen | `stripProduceComments:211` | **no** |
| SFN start | `cmd/a1s/model_sfn.go:27-191` | path+gen | `stripSFNComments:169` (byte-identical copy) | **no** |
| SQS produce | `internal/app/svc/sqs/screen_poll.go:271-306` | path | `ExtractFIFOMeta` + `StripErrorBlock` | **no** |
| SNS publish | `internal/app/svc/sns/screen_publish.go:166-195` | path | `StripErrorBlock` | yes (`:350`) |
| DynamoDB item | `internal/app/svc/dynamodb/flow_write.go:74-` | path | `stripCommentLines` (3rd copy, `helpers.go:242`) | yes (`:181`) |
| S3 new object | `cmd/a1s/model_s3_write.go:36-97` | path | — | yes (`clearS3Editor`) |

Concrete defects this duplication already produced:

- `stripProduceComments` and `stripSFNComments` are byte-identical functions
  in the same package (`kinesis_produce.go:211-223`, `model_sfn.go:169-181`);
  `svc/dynamodb/helpers.go:242` is a third near-copy. The natural home,
  `internal/app/editbuf` (`StripErrorBlock`, `AnnotateErrors`, `BodyHash`
  already live there), has no comment-strip helper.
- Temp-file cleanup is inconsistent: Kinesis, SFN, and SQS never
  `os.Remove` their payload files — message bodies (potentially sensitive)
  accumulate in the temp dir, while the other five flows clean up.
- `sqs.HandleEditorClosed` arms the spinner twice and discards the first
  tick command (`screen_poll.go:301-305`: bare `h.SetBusy(true)` immediately
  followed by `tea.Batch(h.SetBusy(true), …)`).
- Placement is inconsistent with the Carve convention ("each service feature
  lives in its own `internal/app/svc/<name>` cluster",
  `docs/ARCHITECTURE.md` Service Actions): SQS/SNS/DynamoDB flows live in
  their svc packages, but the Kinesis and SFN flows are raw structs on the
  root model (`cmd/a1s/model.go:124,128`) in the composition root.

### F4 — Hot-path JSON parse: `Applies` runs before key-match in registry dispatch

`dispatchServiceAction` evaluates `action.Applies(m, typeName)` before
`key.Matches` (`cmd/a1s/service_actions.go:94-100`). Entry 0 is the logs
action whose gate is `logsReachableForSelected`
(`model_service_actions.go:48`), which — for any non-convention type with
cached detail — calls `selectedRowProps` + `streams.LogGroupFromProperties`,
i.e. `json.Unmarshal` of the full GetResource payload and a recursive walk
(`cmd/a1s/model_streams.go:35-63`, `internal/app/streams/loggroup.go:27-37`).
Every keypress that falls to the default branch (including `j`/`k`
navigation autorepeat on the list) pays that parse. The commit was careful
to keep the per-frame header hint convention-only
(`model_streams.go:130-138`) but missed that dispatch is per-keypress.
Cheap fix: check `key.Matches` first — within one entry the two conditions
are conjunctive, so swapping preserves first-entry-wins semantics exactly.

### F5 — `walkForLogGroup` is nondeterministic for multi-group resources

`internal/app/streams/loggroup.go:44-65` claims a "deterministic" depth-first
walk, but Go map iteration order is randomized; for resources whose
properties carry multiple log-group references (MWAA is explicitly listed in
the doc comment at `loggroup.go:19` and has several
`CloudWatchLogGroupArn`s), repeated `l` presses can open different groups.
Fix: sort object keys before recursing (or define an explicit field-priority
order) and correct the comment.

### F6 — Help screen: index-based splice and hand-duplicated in-surface keys

The hotkey-docs commit made service sections registry-driven, but two
fragilities crept in:

- `helpServiceSections` (`cmd/a1s/screen_help.go:191-209`) rebuilds the
  "CloudWatch & CloudTrail" section by **positional index**
  (`sections[i].rows[0]`, `rows[1]`): inserting or reordering a registry
  entry in that section silently mislabels rows (or panics on a shorter
  slice). It also matches sections by string literal title.
- `inSurfaceHelpRows` (`screen_help.go:211-273`) hand-codes every service's
  in-modal keys (`"x"`, `"r"`, `"o"`, `"U"`, `"space"`, `"L"`, `"t"`,
  `"d"`, `"tab"`…). The same keys are independently hand-coded in each svc
  package's `HelpBindings` (e.g. `sqs/screen_poll_update.go:114-145`) and in
  the actual key handlers (`sqs/screen_poll_update.go:30-60`,
  `dynamodb_host.go:108-135`). Three copies per service; nothing fails the
  build when they drift.

### F7 — Produce rebind only half-applies (in-modal literals)

The rebindable `Produce` binding is honored in the stream panes
(`streams_host.go:43,61` via `Keys.Produce`) and the S3 browser
(`model_s3.go:82`), but the SQS modal matches the literal `"+"`
(`sqs/screen_poll_update.go:48`) and advertises a literal in help
(`:137`), and the DynamoDB results screen matches literal `"+"` and `"e"`
(`dynamodb_host.go:122,117`). A user who rebinds `produce` (the
`keys_test.go` `ctrl+p` case) gets the new key on some surfaces and `+` on
others, while the full-screen help shows the rebound key everywhere
(`screen_help.go:217` tracks the rebind). In-modal keys being
package-owned literals is a deliberate convention (`keys.go:151-153`), but
`produce` was promoted to the rebindable vocabulary
(`RebindableActions`, `keys.go:212-216`) without threading it into the two
modals that own a produce action.

### F8 — Structure holding up well (for balance)

- **Breadcrumbs**: `shellBreadcrumbs`/`overlayReplacesStack`
  (`cmd/a1s/shell_status.go:24-91`) is clean — derived per frame, invariant
  documented, guarded by `TestBreadcrumbOrderingInvariant`. No action needed.
- **Facades**: no leak. Per-service Hosts remain 3-4 methods
  (`internal/app/svc/*/host.go`); streams.Host is still 3. The growth
  pressure shows up instead as (a) per-service fields accreting on the root
  model (`cmd/a1s/model.go:119-133` — expected under Carve, but note the two
  raw flow structs called out in F3), and (b) `loaders_iface.go` (294 lines)
  accumulating per-service client accessors in `--- SVC --- / --- end SVC ---`
  blocks — append-only by convention
  (`docs/recommendations/service-client-convention.md`), acceptable, but it
  is the file WaveScope ranks second-hottest in `cmd/a1s` and the Chiasmus
  community 1 hub; worth a mechanical regrouping when it next gains a
  service.
- **registry.go** (WaveScope's top `cmd/a1s` hotspot) is a large literal
  table by design; the coefficient spike is registry shape, not logic
  complexity. Leave it.
- **Single-overlay model**: `m.overlay` strain is visible but not critical:
  the help overlay hand-rolls a one-deep restore stack
  (`screen_help.go:86,96-101` `prior`), the Kinesis produce prompt needed a
  bespoke text-entry carve-out in the update loop
  (`model_update.go:441-443` `kinesisProduceFocused`), and peeks maintain
  their own stack. These are contained; see §4 cautions before reaching for
  an overlay stack.
- **Minor**: `dispatchDynamoViewer` checks `m.aws == nil` twice
  (`model_service_actions.go:220,225`); dead second check.
- **In progress, noted only**: `view_header.go` `formatHeaderActions` is
  mid-rewrite (2→3-column adaptive grid). Its entropy is moderate-high
  (WaveScope mean bit-cost 228.9, concentrated at fine scales — dense
  branching). Concern to carry into the rewrite: header actions, footer
  help, and fullscreen help all consume different projections of the same
  bindings (`shell_status.go:200-236`); the rewrite should not add a fourth
  hand-maintained projection. No refactor here until it lands.

---

## 2. Refactoring opportunities (ranked)

### R1 — Produce dispatch correctness + uniform write gating (fixes F1, F2, F7)

**Seam**: `handleBrowserKeys`/`handleMutationEntryKeys`
(`cmd/a1s/model_keys.go`) and the svc package write entry points.

**What it does**: makes the registry the first consultation for row-action
keys, so type-gated entries genuinely intercept shared keys; closes the SQS
read-only hole; threads the produce binding to the two literal-bound modals.

**Benefits**: restores the shipped-but-dead SNS publish; makes read-only
mode trustworthy (its core promise); makes `produce` rebind behave as
documented. Prerequisite for feature (e) — no point extending produce flows
that can't be reached or gated.

**Costs / blast radius**: small. Moving `dispatchServiceAction` ahead of the
mutation-entry case changes precedence for all registry keys, but today no
registry entry shares a key with Columns/Errors/Prefetch/Edit/Delete/Tag/
Save/related (`l H M ! i enter Y p x +` vs `c e ctrl+d T ctrl+s o`), so the
only behavior change is the intended `+` fix. Read-only for SQS means
passing a read-only flag (or gate func) into `sqs.Session` at open time —
`m.readOnly` is construction-stable, so this does not grow the Host facade.

**Test impact**: add the missing dispatch-order test ("`+` on a topic row
opens publish; `+` elsewhere opens create"), and a table-driven read-only
audit test that walks every write entry point (see §4). Existing
service/help goldens unaffected.

**Slices**:
1. `fix(keys): consult the service-action registry before the mutation entry keys` —
   reorder in `handleBrowserKeys`, + dispatch-order tests.
2. `fix(sqs): gate produce/consume/redrive in read-only mode` — thread
   read-only into `sqs.Session` (mirror `dynamodb_host.go`'s app-side gate
   or seed the session), + gate tests; delete the false comment at
   `model_service_actions.go:320-326`.
3. `fix(keys): honor the produce rebind in the SQS and DynamoDB modals` —
   pass the produce binding into the two sessions (Keys are already
   value-copied into cluster sessions per the architecture doc), update
   their `HelpBindings`.
4. `perf(actions): match the key before evaluating Applies in registry dispatch`
   (F4) + `fix(streams): make the property log-group scan deterministic`
   (F5). Two tiny commits.

### R2 — Shared "$EDITOR round-trip" flow (collapses F3; unlocks feature e)

**Seam**: a small produce-flow state machine next to (or inside)
`internal/app/editbuf`, generalizing mutate's existing private
`editorCloseWorkflow` (`internal/app/mutate/editor.go:21-51`) — the proven
shape: open(temp template) → ExecProcess → path-matched close → read →
strip → empty-cancel → act → cleanup.

**What it extracts**: temp-file naming + template comment header, the
ExecProcess wrap and `EditorClosedMsg` carrying the path, the path/gen stale
guard, comment stripping (ONE `editbuf.StripCommentHeader`), empty-body
cancellation with a status intent, and guaranteed temp cleanup. The flow
emits typed intents (BodyReady / Cancelled / Failed); each caller keeps its
own act step (PutRecord, SendMessage, StartExecution, PutItem, key prompt)
and its own status strings — app effects stay at existing boundaries.

**Benefits**: deletes two of three identical strippers; fixes the
Kinesis/SFN/SQS temp-file leak in one place; one stale-guard implementation
instead of eight; new produce surfaces (and feature (e)'s file-input /
save-to-file arms) become one-liner compositions. Chiasmus community 4 is
exactly this cluster — it is already a de-facto module, just copy-pasted.

**Costs / blast radius**: medium — eight call sites, each with slightly
different status text and phases (SNS has form/confirm phases around the
editor; SQS parses FIFO meta). Migrate incrementally; do NOT force SNS's
form phases into the shared flow — it wraps only the editor leg.
`model_update.go`'s message routing shrinks but message types should stay
per-flow (the type switch is the documented routing seam).

**Test impact**: unit tests move to the extracted flow (pure: template,
strip, stale, cleanup); each migrated flow keeps its existing behavior tests
green. Opportunity to add the missing temp-cleanup assertions.

**Slices** (one conventional commit each):
1. `refactor(editbuf): extract the shared editor round-trip flow` (+ port
   mutate's `stripCommentLines` as the one stripper; unit tests).
2. `refactor(kinesis): drive produce through the shared editor flow` (also
   moves the flow struct off the root model into `svc/kinesis`, fixing the
   placement inconsistency; cleanup fix lands here).
3. `refactor(sfn): drive start-execution through the shared editor flow`
   (deletes `stripSFNComments`; move to `svc/sfn`).
4. `refactor(sqs): drive produce through the shared editor flow` (keeps
   `ExtractFIFOMeta` as the caller's act step; fixes double SetBusy).
5. `refactor(dynamodb,s3,sns,invoke): adopt the shared flow for the editor leg`
   (mechanical; can split per service if diffs grow).

### R3 — Reusable filter for tableview-based pickers (unlocks feature a)

**Seam**: the pure filter matcher already isolated in
`internal/app/browse/filter_match.go` (substring / `!` exclude / `re:` /
`~` fuzzy), moved to a neutral home (`internal/tui/filterspec` or a
`tableview` sub-feature), plus a small "filtered projection" helper on
`internal/tui/tableview` (`tableview.Model` already owns keyed rows and
safe replacement — `tableview.go:15-60`).

**What it extracts**: parse+match only, and a row-projection helper
(`visible(rows, keys, spec)`); the `/` prompt stays screen-owned (prompt
focus rules differ per surface — contexts modes suppress single-char keys
via their own text-entry checks).

**Benefits**: one filter grammar everywhere (same `!`/`re:`/`~` muscle
memory as the resource list); SSO role picker (`contexts/sso_roles.go:49`),
credential picker and region picker (`contexts/region_workflow.go:23,32`),
and the column picker get `/` for near-free; feature (b)'s types table uses
it on day one.

**Costs / blast radius**: small-medium. `browse` keeps its own projection
pipeline (filter + sort + marks + detail patching are interleaved there —
`list_projection.go`); only the pure spec moves, with browse delegating.
Per the component rules, do NOT migrate the browse list itself onto a
generic component.

**Test impact**: filter_match tests move with the code; add picker filter
tests in contexts (mode-level: filter focus must suppress mode hotkeys).

**Slices**:
1. `refactor(tui): move the filter spec out of browse into a shared package`
   (browse delegates; zero behavior change).
2. `feat(tui): filtered row projection for tableview consumers`.
3. `feat(contexts): '/' filter on the SSO role picker` (the highest-row-count
   picker; proves the seam).
4. `feat(contexts): '/' filter on the credential and region pickers`.

### R4 — Embedded-asset → config seeding seam (unlocks feature d)

**Seam**: `internal/config/defaults.go` (already the single
materialization point: `DefaultConfig`, `DefaultResourceTypeAliases`) plus
the established embed patterns (`internal/app/theme/skin.go:86` embeds
YAML skins; `internal/refs/refs.go:19` and `internal/app/metrics/catalog.go:21`
embed JSON catalogs).

**What it changes**: defaults move from Go map literals (the 50-entry alias
map at `defaults.go:44-96`) to embedded YAML files under
`internal/config/defaults/` parsed at init (with a compile-time-ish test
that they parse and validate); and a first-launch seeding step is added —
today a missing `config.yaml` yields in-memory defaults only
(`store.go:61-68`), and the file is first written on reset
(`reset_config.go:49`) or the first config mutation (`model_scope.go:310`).

**Benefits**: contributors PR YAML, not Go; the user's seeded copy is
in-app/hand editable; default `views:` entries (the `config.Views` schema
landed per `docs/recommendations/views-config.md`) ship the same way.

**Costs**: small; the merge-policy decision is the real work (see §3d).

**Slices**: see feature (d).

### R5 — Single-source the in-surface help rows (fixes F6)

**Seam**: `ServiceAction` gains an optional `SurfaceRows func(km keyMap)
[]helpRow` (or each svc package exports a `HelpRows()` consumed by a
per-section registry hook), replacing `inSurfaceHelpRows`' string-keyed
switch; the CloudWatch splice keys off the action identity instead of
`rows[0]`/`rows[1]`.

**Benefits**: help stops drifting from the modal's real keys; adding a
service surface key is one edit, matching the registry's stated contract
("dispatch and help are closed for modification",
`service_actions.go:9-14`).

**Costs**: small but help-golden churn; sequence AFTER R1 slice 3 (produce
binding threading) and after the in-flight header rewrite lands, so goldens
only move once.

**Slices**: 1. key the CloudWatch splice by identity; 2. move per-service
rows behind the registry/package seam (goldens updated once).

**Ranking**: R1 → R2 → R3 → R4 → R5. R1 is correctness; R2/R3/R4 are sized
to unlock features e/a+b/d respectively; R5 is hygiene that should ride
behind the others.

---

## 3. Feature scoping

### a. Universal table functionality (`/` filter on pickers; horizontal scroll)

- **Depends on**: R3.
- **Approach**: filter spec + tableview projection (R3), then per-picker `/`
  wiring inside the contexts mode registry (`contexts/modes.go` — note this
  is WaveScope's hottest `internal/app` file; add per-mode key handling in
  the mode entries, don't grow a central switch). Pickers:
  `TableModeA1SSSOAccountRoles` (`sso_roles.go`),
  `TableModeResourceCredentialSelect` and `TableModeResourceRegionPicker`
  (`region_workflow.go`, `modes.go:138-166`). Also worth wiring: the
  column picker (`internal/app/browse/screen_columns.go`) and the Kinesis
  shard table.
- **Horizontal scrolling**: browse's column panning is list-specific
  (`browse/list_projection.go:94` `panColumns`, keyed in
  `screen_list.go:282-286`); the pickers are narrow (2-4 columns) and don't
  need it. Recommend deferring generalized horizontal scroll until a
  concrete wide table exists (the types table in (b) is the first
  candidate); if needed, extract a windowed-column projection from browse
  the same way as the filter spec.
- **Also appropriate**: filter-count in the body title (the
  `tableTitleWithFilter` pattern, `view_header.go`), and `esc` clears
  filter-before-closing semantics copied from the resource list.
- **Effort**: M (R3 included), S after R3.
- **Risks**: text-entry suppression — every contexts mode gates single-char
  hotkeys through its own focus checks; a filter prompt must register with
  `TableTextEntryFocused` or rebind-conflicts leak through. Test at the mode
  level.

### b. `types` command (sorted table of known types)

- **Depends on**: R3 (filterable, sortable table); independent of R1/R2.
- **Data sources** (all existing):
  - Type names: global public type list in `scopecache` (shared across
    scopes, per `docs/ARCHITECTURE.md` Session Caches) + per-scope
    `typeCache` for what is actually enabled in the active scope (a group
    scope unions its members) → drives the Faint rendering.
  - Mutability/operations: `typecache.Description.ProvisioningType`
    (`internal/typecache/typecache.go:31-38`): `FULLY_MUTABLE` → full CRUD;
    `IMMUTABLE` → no in-place update (delete+recreate warning already
    exists); `NON_PROVISIONABLE` → list/read only. Operations need no new
    AWS call — they derive from provisioning type exactly as the create
    block and edit warning already do.
  - Description/status: extend `typecache.Description` with the
    DescribeType `Description` and `DeprecatedStatus` fields (append-only
    JSON, cache-compatible). Populate lazily: render rows immediately from
    the name list, fill description/mutability cells as cached
    descriptions exist, fetch on selection — do NOT DescribeType the whole
    registry eagerly (thousands of types).
- **Wiring**: one `builtinCommand{name: "types"}` entry
  (`cmd/a1s/command_palette.go:20-50` — the table is the single vocabulary
  site). Surface: a new `cmd/a1s` screen over `tableview` + R3 filter — NOT
  a contexts table kind (contexts owns credential/scope domain; types are
  browse domain). Enter: if a scope is active, run the existing activation
  path with the selected type (the same `activeScope.resourceType` route
  startup uses); else open the scope table with the type remembered.
  Breadcrumb: global screen → `overlayReplacesStack` if an overlay, or its
  own screen crumb.
- **Effort**: M.
- **Risks**: group-scope "enabled anywhere" requires the per-member type
  lists to be loaded — render Faint only from cached lists and refine as
  lists land (stale-guard by scope per the existing `(scope, type)` recipe);
  sorting thousands of rows is fine but filter-first UX matters (R3).

### c. In-app alias editing from the `aliases` table

- **Depends on**: nothing above (can land any time); shares validation with
  the `:alias` command.
- **Today**: `TableAliases` renders read-only rows
  (`contexts/table_rows.go:19-26`); creation exists only via `:alias <a>
  [type]` whose validation lives app-side in
  `resolveCreateAliasCommand` (`cmd/a1s/command_palette.go:182-217`) —
  built-in-command shadowing, duplicate, and type-conflict checks — executed
  at `screen_resourcetype.go:158`. Persistence seam exists:
  `contexts.Host.ApplyConfigMutation`/`PersistConfig`.
- **Approach**: add two mode entries to the contexts mode registry
  (`modes.go:61+`, the documented extension point: "adding a mode is one
  entry here"): an alias prompt (reuse the `prompt_rename.go` machinery —
  same single-line validated prompt shape) and a delete confirm (reuse
  `TableModeDeletePrompt` patterns). Validation: extract the pure rule set
  from `resolveCreateAliasCommand` into a shared validator; the
  built-in-command reserved list is an app concept, so pass the reserved
  names into contexts at construction (a value, not a Host method — no
  facade growth).
- **UX sketch**: on the aliases table — `a`/`+` new alias (prompt:
  alias → type token with the existing completion list), `e`/enter on a row
  edits the alias's target type (prefilled prompt), `r` renames the alias,
  `ctrl+d` deletes (confirm). Conflicts render inline in the prompt exactly
  as scope-alias conflicts do. Rows grouped per type as today.
- **Effort**: S/M.
- **Risks**: alias namespace is shared with the command-palette first-token
  namespace — the validator extraction must keep the shadowing rules
  byte-compatible or `:alias` and the table will accept different inputs.
  `modes.go` is the hottest internal file; keep new logic in the mode
  entries' own files (`prompt_*.go` siblings), not the registry.

### d. Embedded YAML defaults (views / relationships) seeded into config

- **Depends on**: R4.
- **Design**:
  1. `internal/config/defaults/aliases.yaml` + `defaults/views.yaml`,
     `//go:embed`-ed (pattern: `theme/skin.go:86`); `DefaultConfig()` parses
     them once (panic-free: a failing parse is a build/test failure, with a
     unit test asserting the embeds validate against the live schema and the
     alias rules).
  2. First-launch seeding: startup writes `DefaultConfig()` to disk when
     `config.yaml` is absent (today `LoadConfig` returns defaults in memory
     only, `store.go:61-68`); `--reset-config` already writes it
     (`reset_config.go:49`). After seeding, the persisted file is
     authoritative — the existing posture (`defaults.go:36-40`: "after
     config is loaded, the persisted map is authoritative and may remove or
     override these defaults").
  3. Merge policy on upgrade: **seed-only-on-create**. No silent merging of
     new baked defaults into an existing user config — a removed alias
     reappearing after upgrade is a trust violation. Document that
     `--reset-config` is the re-sync path. (If demand appears later, an
     explicit `:defaults diff/apply` command beats implicit merging.)
  4. Default `views:` ship as embedded YAML entries for the popular types
     (the `config.Views` schema, `config.go:52-56`) — contributors PR the
     YAML.
- **Field relationships**: keep `internal/refs/catalog.json` as a
  generated, embedded asset — it is machine-derived with provenance
  (`refs.go:1-10`) and thousands of entries; converting it to hand-edited
  YAML config would be a quality regression. If user-extensible links are
  wanted, add a small `relationships:` config section that OVERLAYS the
  catalog (additions/suppressions), seeded empty. Same for the metrics
  catalog.
- **Effort**: M (S for aliases/views seeding; the overlay section is the M).
- **Risks**: config schema growth (`views:` is in; a `relationships:`
  overlay needs the same validation rigor as aliases); first-launch write
  must not fight the encryption gate (config.yaml is the non-sensitive file,
  so it doesn't — but keep the seed write out of the credstore path).

### e. Save-message/item + produce-from-file (SQS, Kinesis, DynamoDB)

- **Depends on**: R1 (reachability + gating first), R2 (the flow seam).
- **Approach**: two new arms on the shared flow of R2:
  - **Produce-from-file**: alternate flow entry that opens
    `internal/tui/filepicker` instead of `$EDITOR` — exactly the S3 upload
    pattern (`model_s3_write.go:100-110` `dispatchS3Upload` +
    `updateS3FilePicker`), then feeds the file bytes to the same act step.
    Key: `U` (shift-u) inside each surface, mirroring S3's upload key so
    the vocabulary stays consistent ("`+` author, `U` from file").
  - **Save-to-file**: on the selected SQS message / Kinesis record (peek) /
    DynamoDB item, `km.Save` (ctrl+s) opens a path prompt prefilled with a
    slugged default — the existing patterns: `mutate.OpenSaveExport` path
    prompt + `ExportSlug` (`mutate/export.go:17-56`) and S3's
    `BeginExportPath` (`svc/s3/prompt_flow.go:39-50`). Write is a plain
    `os.WriteFile` command with a result status; no AWS call.
- **Surfaces touched**: `svc/sqs` (results sub-state), Kinesis pane
  (`streams_host.go` interception + peek state), `svc/dynamodb` (results +
  item detail). Help rows via R5 (or hand-spliced if R5 is deferred —
  accept the third copy consciously).
- **Effort**: M total (S per service once R2 exists; L if attempted without
  R2 — three more bespoke flows).
- **Risks**: file size caps for produce-from-file (SQS 256KB, Kinesis 1MB
  records — validate before the AWS call with a clear status); FIFO
  metadata cannot ride file content comments cleanly — for file-produce on
  FIFO queues prompt for GroupID inline (the Kinesis partition-key prompt
  pattern, `kinesis_produce.go:148-184`); save paths need the same
  overwrite/ownership care as export.

---

## 4. Adjacent directions and cautions

### Worth following up

- **Read-only audit test**: a table-driven test that enumerates every write
  entry point (registry `ReadOnly` entries, mutation entry keys, in-modal
  write actions) and asserts the gate fires. F2 existed because gating is
  convention, not contract. Cheap and durable.
- **Dispatch-order guard**: the produce/Create overload (F1) is a class:
  any future registry entry on a shared rebindable key has the same trap.
  After R1, add a test that walks `serviceActions` and asserts no entry's
  default binding is shadowed by an earlier `handleBrowserKeys` case.
- **`selectedRowProps` memoization**: if F4's key-match reorder ever stops
  sufficing (e.g. a future per-frame property gate), cache the parsed
  log-group result keyed by `(ref, gen)` next to the detail cache rather
  than re-parsing.
- **`loaders_iface.go` regrouping**: when the next service lands, split the
  per-service accessor blocks into the existing `aws_<svc>.go` files the
  convention already names — mechanical, zero behavior.
- **Backlog fit**: alarms-as-source and stack-events-as-source
  (post-release #6/#7) ride the streams `Source` interface untouched by
  anything here; Logs Insights (#8) and list-scan (#13) are likewise
  orthogonal. Note the HOLD in `post-release.md:3-8` (no backlog code until
  live-infra CI lands) governs those items — the R1/R2 fixes here are
  app-correctness work on already-shipped features, not backlog items, but
  confirm that reading with the maintainer before implementation.

### Cautions / bad ideas

- **Do not build an overlay stack** to "fix" the single `m.overlay` value.
  The strain points (help `prior`, produce prompt focus) are one-deep and
  contained; peeks already have a dedicated stack with its own stale
  semantics. A general stack reopens every transition's status/spinner/size
  ordering — the same ground the rejected 2026-06 transition-helper
  evaluation covered (`docs/ARCHITECTURE.md` Update Dispatch). Revisit only
  if a third independent restore-stack appears.
- **Do not migrate the browse list onto a generic filter/table component**
  (feature a's tempting overreach). Its projection interleaves filter, sort,
  marks, sparse-detail patching, and group fan-out; hiding that in a generic
  component obscures row semantics. Share the pure spec only.
- **Do not convert the refs/metrics catalogs to hand-edited config YAML**
  (feature d's tempting overreach) — generated provenance beats editability;
  overlay, don't replace.
- **Do not centralize in-modal keys into the ServiceAction registry.**
  In-surface keys are deliberately package-owned (the registry covers
  row-level entry actions); R5 single-sources the HELP for them, not the
  dispatch. Full centralization would route every modal keystroke through
  the root — the opposite of the carve.
- **Do not start tag-query scopes (v1.2) opportunistically** while touching
  the scope/types surfaces — it has a recorded decision that it needs a spec
  session first (`post-release.md:83-84`).
- **`formatHeaderActions`**: leave alone until the in-flight rewrite lands;
  then re-run the WaveScope pass before deciding anything.

---

## 5. Suggested execution order

| # | Item | Size | Why here |
|---|------|------|----------|
| 1 | R1.1 produce dispatch fix (+ tests) | S | shipped feature is broken |
| 2 | R1.2 SQS read-only gate | S | safety promise violated |
| 3 | R1.3 produce rebind threading; R1.4 perf/determinism micro-fixes | S | finishes the produce-unification debt |
| 4 | R2 shared editor flow (slices 1-5) | M | kills the 8-way duplication; gate for (e) |
| 5 | Feature (e) save/produce-from-file | M→S | rides R2 while the flow work is warm |
| 6 | R3 filter seam (slices 1-2) | S/M | pure extraction |
| 7 | Feature (a) picker filters | S | rides R3 |
| 8 | Feature (c) alias editing | S/M | independent; any time after 3 |
| 9 | R4 + feature (d) embedded defaults + seeding | M | config-policy decision needed first |
| 10 | Feature (b) types command | M | wants R3 + the (d) decision on defaults |
| 11 | R5 help single-sourcing | S | last: after produce keys and the header rewrite settle |

Next logical small action: implement R1 slice 1
(`fix(keys): consult the service-action registry before the mutation entry keys`)
with the two dispatch-order tests — it is one reorder in
`cmd/a1s/model_keys.go` plus tests, restores SNS publish, and de-risks every
later produce decision. Validation: `go test ./cmd/a1s/...` plus the keys
guard tests; help goldens are untouched by the reorder.

## Addendum (2026-06-12): maintainer additions before handoff

Status: R1.1 (produce dispatch order) and R1.2 (SQS read-only gate) SHIPPED
in d4daedd. The header rewrite (3-column priority grid) landed in 4e6b8f6,
so R5's "wait for the header to settle" gate is satisfied.

New items joining the worklist:

- **A1. `ctrl+s` is the universal save hotkey (design rule).** Every
  save-to-file action binds through `km.Save` ("save", default ctrl+s),
  never a literal: feature (e)'s save-message/record/item for
  SQS/Kinesis/DynamoDB, and a new "save visible events to file" on the
  event-stream pane. CONFLICT to resolve: the DynamoDB query form's
  ctrl+s = scan (cmd `internal/app/svc/dynamodb`) — phase-scoped so it never
  literally collides, but it violates the rule; move scan to `S` in the
  query form unless the maintainer objects. Rides feature (e)/R2.
- **A2. Column picking for trail-shaped event tables.** The `H` history and
  `:changes` watch tables gain the `c` column picker over a defined catalog
  of CloudTrail event fields (time, event name, user, source IP, region,
  resources, error code, …). The logs pane stays two-column. Rides R3
  (reusable table seam) — add to R3's scope, sized S/M on top of it.
- **A3. Metrics/dashboard config section.** The embedded metrics catalog
  becomes a user-extensible `metrics`/`dashboards` config section (own views
  per type, custom CW metric views, `:metrics <name>`), seeded via the
  feature-(d) loader. Design doc:
  docs/recommendations/metrics-config-design.md (Fable sketch, in review).
  Slots alongside R4/feature (d) — same loader, never a second one.

Tag-query scopes (v1.2): the spec session happened 2026-06-12 — decisions
recorded in docs/recommendations/post-release.md §v1.2. Still spec-first in
specs/a1s.allium before any implementation.
