# Post-release backlog (v1.1 candidates)

HOLD (2026-06-11): no implementation of remaining code items until the
service-wave live infra is pushed and CI-validated on chucklehead-dev/a1s.
Remaining scoped-but-not-started code items: #6 alarms source, #7 stack
events source, #8 Logs Insights, #13 list-scan. Non-code items (#11 bombadil
issue, testworld blog) deferred. The v1.2 tag-query-scopes feature still
needs its spec session.

SHIPPED in v1.1 (2026-06-11): items 1 (bulk tag editor), 2 (SSM sessions —
key `!`, shells + port-forwarding, terraform/live-ssm-fixture stack), and
3 (IAM policy pretty-printing). Remaining numbering kept for reference.

Maintainer-approved queue, ordered. Each item names its prerequisite machinery
(all landing in v1), so these are consumers, not redesigns.

1. **Bulk tag editor** — LANDED (v1.1): mark rows → `T` → modal form
   (set/remove a tag) → batched `UpdateResource` RFC 6902 patches through the
   existing confirm/progress flow. Consumes: marks, mutation machinery, tag
   columns (makes them round-trip). See `docs/screens/tag-editor.md`.
2. **SSM sessions** — shells AND port-forwarding together (maintainer
   decision): row action on SSM-managed `AWS::EC2::Instance` →
   `ssm:StartSession` with the row's origin-scope credentials → ExecProcess
   handoff to `session-manager-plugin` (the $EDITOR pattern; clear install
   hint when missing). Port forwarding = `AWS-StartPortForwardingSession`
   document, same machinery. Gated OFF in read-only mode + confirm modal
   naming instance and role. Live coverage via a SEPARATE cost-isolated
   terraform fixture stack (`terraform/live-ssm-fixture/`, one SSM-managed
   nano instance) so the default fixtures apply stays free — never part of
   the standard fixture lane.
3. **IAM policy pretty-printing in detail view** — detect URL-encoded/minified
   policy documents in resource properties and render indented JSON in the
   YAML view. Tiny QoL, outsized feel.
4. **Metrics pane** — `M` on a row: 2×2 preset chart grid (sparkline/line)
   via ntcharts **v2 branch** (`github.com/NimbleMarkets/ntcharts/v2`, plain
   string rendering only — no second component model; thin app-effect-free
   wrapper in `internal/tui/chart`). Data: one batched
   `cloudwatch:GetMetricData` per pane through `internal/awsclient` +
   fetch-pool rate keys + stale guards. Needs a curated embedded
   type→metrics/dimension catalog (~10 popular types; precedent: the
   relationship-refs catalog). Mock: `GetMetricData` under the smithy gate
   with deterministic world series → golden-testable charts.
5. **Row-staleness matcher** — consume the scope watch's `WatchEventsMsg`
   (typed `Resources[]` already on `StreamEvent`), intersect with loaded row
   identifiers, mark/refresh hits. The principled auto-refresh.
6. **CloudWatch Alarms as a stream source** — alarm state transitions through
   the existing stream-source interface; ALARM-count status badge beside the
   watch badge.
7. **CloudFormation stack events as a stream source** —
   `DescribeStackEvents` on `AWS::CloudFormation::Stack` rows; third source,
   zero pane changes; IaC users' native change history.
8. **CloudWatch Logs Insights** — `StartQuery`/`GetQueryResults` with a query
   input UX and per-GB cost guardrails. Deliberately deferred: v1's
   server-side `filterPattern` + in-pane search covers grep-shaped needs.
9. **Move `account:ListRegions` into the Go testworld mock** — replaces the
   `tests/vhs/account-mock.js` node sidecar.
10. **Copy-identifier row action** — first explicit row action (the
   architecture docs' "no action menu" stance assumes explicit actions exist).
11. **File the upstream Bombadil resize-race issue** — draft ready at
   `docs/testing/bombadil/upstream-resize-race.md`.
12. **Deep CloudTrail history (trail/Lake discovery)** — opt-in stream source
   behind `DescribeTrails`; v1 uses the free 90-day event history only.
13. **List-scan resolution for true secondary keys** — for related-jump
    references that ARN derivation cannot recover (e.g. `GroupId` vs PI
    `Id`): on enter, list the target type in the row's scope, match the
    secondary value, fetch by the found primary identifier. Bounded pages,
    cancellable, status-visible ("searching <type>…"); stays dimmed-by-default
    behavior otherwise. Consumes: peek machinery, fetch pool.
14. **Type-picker stale palette text** — LANDED: `enter()`'s non-cached path
   now calls `SetValue("")` before showing the loading state, matching the
   cached path and `showCommands`. Regression test added.
   Was: cosmetic wart found during demo recording: the picker opened by scope
   activation inherits prior input.

## v1.2 — first designed feature (spec session held 2026-06-12)

**Tag-query scopes + global find**: a third scope kind = base (region
scope/group) + tag filter expression — persisted in the scope table from DAY
ONE (alias, accent, resume all apply). Backend: Resource Groups Tagging API
first (always available, tagged-only — documented honestly); AWS Resource
Explorer as a fast-follow backend behind the same interface (full
name/ARN/ID search, needs per-region index). Results table is heterogeneous
and read-mostly (`Type | Identifier | Region | tags`): enter peeks detail,
`o` related works; marked DELETE later via the existing per-row origin
routing extended to per-row type; other mutations stay on per-type surfaces.
`:find <name>` feeds the same surface.

Maintainer decisions (2026-06-12 spec session):

1. **Query model — mirror RGTA exactly.** The scope's filter is a list of
   `{key, values[]}` entries with the API's native semantics: AND across
   keys, OR within a key's values, key-with-no-values = "tag exists". No
   invented DSL; richer name/ARN search arrives with the Resource Explorer
   backend behind the same query interface.
2. **Creation — form + command prefill.** A new kind in the scope table's
   create flow (base picker: region scope or group; tag filter rows;
   alias/accent — consistent with existing scope creation), plus a
   `:scope tag env=prod team=x` style command that opens that form
   PRE-FILLED (one validation path, never headless-create).
3. **Results v1 — mixed table only.** The heterogeneous table with enter =
   peek, `o` = related, `/` = client-side filter (including by type).
   Per-type drill (jump into the normal full-featured per-type list scoped
   by the tag query) is the designed fast-follow, NOT v1.
4. **`:find` — ephemeral + explicit save.** `:find <name>` runs an ephemeral
   query into the same results surface — no scope-table row, nothing
   persisted (prompt history recalls it). An explicit "save as scope" action
   on the results promotes a refined query to a persistent tag scope via an
   alias prompt.

Additional constraints reaffirmed in the session: group bases fan the RGTA
query out per member region; the scope-watch badge and marked-DELETE are
deferred for tag scopes; the backend hides behind one query interface so
Resource Explorer can swap in; the new scope kind is a config-schema touch
(version/migration care, alias reservations, resume). Spec-first: model the
new scope kind, surfaces, and rules in specs/a1s.allium before
implementation.
