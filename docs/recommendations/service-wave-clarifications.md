# Service Wave — Clarification List for the Maintainer

Short, decision-shaped. Each item is a global-hotkey override the key map wants
(per the locked hotkey policy) or a genuine design fork not resolvable from
precedent. Options are A/B with implications.

---

## C-1. Data-driven fullscreen-help section struct contract

The service-extension registry feeds the data-driven fullscreen help (in flight
on another branch) a list of help sections grouped by `Section`. The two branches
must agree on the section struct.

- **Option A (preferred):** the help branch accepts a provider function the root
  model owns, returning `[]HelpSection{ Title string; Bindings []key.Binding }`.
  The service registry implements `serviceHelpSections(...) []HelpSection`.
  Implication: minimal coupling; only the return type changes if the struct name
  differs.
- **Option B:** the service registry writes directly into the help branch's
  internal section list.
  Implication: tighter coupling, two branches edit the same type, more merge
  risk.

**Decision needed:** confirm the `HelpSection{Title, Bindings}` shape (or give
the real one) so both branches converge in review.

---

## C-2. Shared upload hotkey — propose `U`

File upload "gets a NEW dedicated hotkey shared by all future upload-capable
modes" (locked). We must pick the key now so it is reserved wave-wide.

- **Option A (proposed):** `U` (uppercase). `u` is currently unbound; uppercase
  reads as "Upload," leaves lowercase `u` free for a future per-type meaning,
  and does not collide with any global binding.
- **Option B:** `ctrl+u`. Avoids any shift-key ambiguity but is less mnemonic and
  collides with common readline "kill line" muscle memory in input contexts
  (mitigated by text-entry suppression, but still).

**Decision needed:** bless `U` as the shared upload key (or pick `ctrl+u`).

---

## C-3. `Y` presigned-URL copy — semantic extension of copy-identifier (OVERRIDE)

`Y` is the existing global copy-identifier (OSC 52) action. For S3 objects the
wave wants `Y` to mean "copy a presigned GET URL." This is a same-clipboard,
same-"copy something about this row" extension, but it changes what `Y` copies
in the S3 object context — a common-hotkey semantic override per the policy, so
it needs sign-off.

- **Option A (proposed):** `Y` = copy presigned URL on S3 objects; `Y` keeps
  copy-identifier everywhere else. Type-modal, so no ambiguity in practice.
- **Option B:** give presigned-URL its own new key (e.g. `L` for "link") and
  leave `Y` strictly copy-identifier everywhere.

**Decision needed:** approve the `Y` extension (A) or assign a separate key (B).

---

## C-4. Spec-module `use`-import deferral

Tested: allium 3.2.3's `use` establishes check-set membership but does **not**
import symbols across files (named-import forms are not valid grammar). So
per-service draft modules must each re-declare the shared external types they
reference.

- **Option A (proposed):** ship self-contained per-service draft files now, each
  re-declaring only its needed externals (clearly marked "mirrors a1s.allium").
  Collapse into a `use "a1s.allium"` base later when symbol import lands.
  Implication: small honest duplication now, trivial migration later.
- **Option B:** wait for an allium version with symbol import before drafting
  per-service modules; draft everything in one combined file meanwhile.
  Implication: blocks the spec drafts on an upstream allium feature, or produces
  one large combined draft.

**Decision needed:** confirm A (self-contained drafts now) vs B (wait / combine).

---

## C-5. S3 object-open size cap default

`o` opens an object for viewing with a size guard. Need a default cap.

- **Option A (proposed):** 5 MiB default, configurable via `config.yaml`
  (`s3.maxViewBytes`). Above it: refuse with a status line suggesting export.
- **Option B:** smaller (1 MiB) for snappier TUI; larger objects always export.

**Decision needed:** pick the default cap (and confirm it's config-overridable).

---

## C-6. SQS peek visibility-timeout value

Peek uses `ReceiveMessage`, which necessarily starts a visibility timeout (no
true side-effect-free peek exists). Need the timeout we request.

- **Option A (proposed):** request the *minimum* practical visibility timeout
  (e.g. 1s, or the smallest the queue permits) so peeked messages reappear
  almost immediately for other consumers; document the side effect inline.
- **Option B:** use the queue's default visibility timeout (less surprising
  relative to the queue config, but holds messages invisible longer).

**Decision needed:** minimum-timeout peek (A) vs queue-default peek (B).

---

## C-7. (Design fork) Kinesis tail into the stream pane vs a dedicated surface

The locked decision says shard tailing feeds "the STREAM PANE machinery." That
machinery (the `streams` cluster) is on the v1.1/contexts-carve lineage, not on
this branch. Confirming the integration assumption:

- **Option A (assumed):** Kinesis records flow through the existing
  `streams.Pane` as a new stream *source*, exactly like the post-release
  CloudTrail/Alarms/StackEvents sources — zero pane changes, just a source
  adapter. Records map to the pane's row shape (timestamp / key / body summary).
- **Option B:** Kinesis needs a dedicated tail surface because record semantics
  (per-shard offsets, iterator types) don't fit the stream-source interface.

**Decision needed:** confirm Kinesis is a stream *source* (A) — the design
assumes A. If the stream-source interface can't carry per-shard local offsets,
flag it so the pane gets a small extension instead of a new surface.

---

## Maintainer resolutions (2026-06-11)

- **C-1** → A: registry exposes `[]HelpSection{Title,Bindings}` provider; root model owns it.
- **C-2** → A: shared upload hotkey is **`U`** (uppercase), reused by all future upload-capable modes.
- **C-3** → A APPROVED: `Y` copies a presigned URL on S3 objects, copy-identifier elsewhere (type-modal override, sanctioned).
- **C-4** → A: ship self-contained per-service `.allium` drafts now; collapse to a `use` base when allium symbol-import lands.
- **C-5** → A: S3 object-view cap **5 MiB**, config key `s3.maxViewBytes`.
- **C-6** → user-specified with defaults: the SQS poll form EXPOSES a visibility-timeout field (and the peek/consume choice); default = the queue's configured visibility timeout. Document the receive-count/DLQ-redrive side effect prominently.
- **C-7** → A: Kinesis records flow through the existing stream pane as a new source; if the source interface cannot carry per-shard local offsets, the implementing agent reports back before forking to a dedicated surface.

Bonus scope confirmed: the props shape-detector generalization (slice 1) covers Step Functions `Definition`, EventBridge `EventPattern`, CloudWatch `DashboardBody`, and API Gateway OpenAPI `Body` alongside the existing IAM `Statement` — all render-time-only, export-faithful.
