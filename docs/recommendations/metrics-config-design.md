# Metrics Config: User-Extensible Metric Views (2026-06-12)

Design sketch for promoting the embedded metrics-pane catalog
(`internal/app/metrics/catalog.json`) into a user-extensible `metrics:`
section of `config.yaml`: per-resource-type views that override/extend the
built-ins, plus free-standing named CloudWatch views opened from the command
palette. This is the metrics-specific instance of the accepted feature-d
direction (`docs/recommendations/recent-features-refactor-plan.md` §3d / R4):
defaults live as embedded YAML in the repo, are seeded into the user's config
at first launch / `--reset-config`, and the persisted file is authoritative
afterwards.

Status: recommendation only. No code changed.

Maintainer ask (near-verbatim): "I want the currently defined metric views to
be a new `metrics` or `dashboard` section of the config that users can extend
with their own views for our types, or custom CW metric views."

## Source And Scope

- Catalog today: `internal/app/metrics/catalog.go` (embedded JSON, type →
  namespace + 1..4 preset metrics, dimension `source` recipes), `query.go`
  (BuildBatch, the 1h/3h/24h/7d range ladder with derived periods),
  `screen_pane.go` / `pane_view.go` (pane lifecycle, gen guard, 2×2 grid via
  `internal/tui/chart.Grid`), `cmd/a1s/model_metrics.go` (`M` gate,
  origin-scope getter resolution).
- Config precedents: `internal/config/config.go` (`views:` per-type map,
  `keybindings:` widen-not-break overrides), `defaults.go`
  (`DefaultConfig()` materialization), `store.go` (missing file → in-memory
  defaults; no first-launch write today), `cmd/a1s/main.go:125-133`
  (`appkeys.Validate` startup warnings to stderr — the validation-surface
  precedent), `cmd/a1s/reset_config.go` (reset writes `DefaultConfig()`).
- Palette precedent for named-argument commands: `:theme <name>`
  (`cmd/a1s/command_palette.go` `resolveThemeCommand`, usage-listing on bare
  invocation).
- Spec: `specs/a1s.allium` — `MetricsPane` surface, `OpenResourceMetrics` /
  `RefreshMetricsPane` / `ChangeMetricsRange` rules, `CloudWatchMetricsApi`
  contract (invariants `MetricsLoadIsOneBatchedCall`,
  `MetricReadsAreWindowBounded`).
- Refactor-plan constraints honored: ride R4's embedded-YAML defaults loader
  (`internal/config/defaults/`), do not invent a second one; §4's "overlay,
  don't replace" caution applies to the GENERATED refs catalog — the metrics
  catalog is hand-curated (~10 types, 33 entries), so moving its content into
  the config schema is appropriate and is what the maintainer asked for.

## Decision Summary

| Question | Decision |
|---|---|
| Section name | One section, `metrics:` (not `dashboards:` — the pane, key `M`, package, and spec all say "metrics"; "dashboard" over-promises multi-resource composition) |
| One section or two | One, with two sub-maps: `metrics.views` (per CFN type) and `metrics.custom` (free-standing named views) |
| Catalog format | `catalog.json` is deleted; built-ins become `internal/config/defaults/metrics.yaml` in the SAME schema as `metrics.views` (one format) |
| Merge | Named-view override per type: merge key is `(type, view name)`; same name replaces the built-in, new names append; `charts: []` suppresses |
| Grid | Derived from chart count (1..4), as `chart.Grid` already does (1 chart → 1 column; 2-4 → two columns). No `layout:` key |
| Templating | `{token}` substitution; tokens are the six existing derivation recipes plus `{region}`/`{accountId}`; no property paths in v1 |
| Multi-view UX | `M` opens the first merged view; `tab`/`shift+tab` cycle; header shows `view:<name> (i/n)` |
| Custom views | `:metrics <name>` palette command; runs against the active region scope |
| Seeding | Feature-d posture: full built-in catalog seeded into NEW configs (first launch + `--reset-config`); existing configs untouched — built-ins apply via merge whenever the section/key is absent |
| Validation | `metrics.Resolve` returns (catalog, warnings); warnings to stderr at startup like `appkeys.Validate`; invalid charts are dropped, never sent (a bad stat fails the whole batched call server-side) |

## 1. Config Schema

One new optional top-level key. Zero value = built-ins only (existing
behavior, byte-identical pane). Schema version stays 3 — purely additive,
same posture as the `skin:`/`theme:` additions.

### 1a. Per-type views (`metrics.views`)

Keyed by CloudFormation type name (yaml.v3 preserves key case — the reason
this package avoids viper). Each type maps to a LIST of named views; the
built-in catalog ships every type with exactly one view named `default`.

```yaml
metrics:
  views:
    AWS::Lambda::Function:
      # Same name as a built-in view => replaces it wholly.
      - name: default
        namespace: AWS/Lambda          # view-level default namespace
        charts:
          - label: Invocations
            metric: Invocations
            stat: Sum
            dimensions:
              FunctionName: "{identifier}"
          - label: p99 duration
            metric: Duration
            stat: p99
            dimensions:
              FunctionName: "{identifier}"
          - label: Throttles
            metric: Throttles
            stat: Sum
            dimensions:
              FunctionName: "{identifier}"
          - label: Error budget burn      # mixes in a custom namespace
            namespace: MyCompany/Lambda   # per-chart override of the view default
            metric: ErrorBudgetBurn
            stat: Average
            dimensions:
              FunctionName: "{identifier}"
      # New name => appended after the built-ins; cycle to it with tab.
      - name: concurrency
        namespace: AWS/Lambda
        range: 3h                      # optional default rung of the [/] ladder
        charts:
          - label: Concurrent executions
            metric: ConcurrentExecutions
            stat: Maximum
            dimensions:
              FunctionName: "{identifier}"
          - label: Async backlog age
            metric: AsyncEventAge
            stat: Maximum
            dimensions:
              FunctionName: "{identifier}"
    AWS::SQS::Queue:
      # Suppress the built-in default view for a type entirely.
      - name: default
        charts: []
```

### 1b. Free-standing custom views (`metrics.custom`)

Named views not tied to a row or type: arbitrary namespace/metric/dimensions
with literal values. Opened with `:metrics <name>`; queried against the
ACTIVE scope's region/credentials (see §4).

```yaml
metrics:
  custom:
    payments-health:
      range: 24h
      charts:
        - label: API 5XX
          namespace: AWS/ApiGateway
          metric: 5XXError
          stat: Sum
          dimensions:
            ApiName: payments-api
        - label: API p99 latency
          namespace: AWS/ApiGateway
          metric: Latency
          stat: p99
          dimensions:
            ApiName: payments-api
        - label: DLQ depth
          namespace: AWS/SQS
          metric: ApproximateNumberOfMessagesVisible
          stat: Maximum
          dimensions:
            QueueName: payments-dlq
        - label: Estimated charges        # dimensionless metrics are legal
          namespace: AWS/Billing
          metric: EstimatedCharges
          stat: Maximum
          period: 21600                   # optional pinned period (seconds)
          dimensions:
            Currency: USD
```

### Field reference

| Field | Where | Required | Notes |
|---|---|---|---|
| `name` | view (in `views:` lists) | yes | lowercase token `[a-z0-9][a-z0-9_-]*`, unique per type; `default` is the built-in's name. Custom views are named by their map key, same token rule |
| `namespace` | view and/or chart | chart-effective namespace required | chart value overrides the view default |
| `range` | view | no | one of the ladder labels `1h` `3h` `24h` `7d`; the pane OPENS at this rung (default `1h`); `[`/`]` still step |
| `charts` | view | yes | 1..4 entries (`[]` only as suppression in `views:`) |
| `label` | chart | no | defaults to `metric` |
| `metric` | chart | yes | CloudWatch MetricName |
| `stat` | chart | yes | `Average` `Sum` `Minimum` `Maximum` `SampleCount`, or percentile/trimmed-mean `pNN(.N)` / `tmNN(.N)` |
| `period` | chart | no | seconds; pins this chart's period across range changes; default = the ladder rung's derived period (the ~60-bucket heuristic in `query.go`) |
| `dimensions` | chart | no | map DimensionName → value template; empty is legal (account-level metrics) |

Go shape in `internal/config` (persisted types only — derivation/merge logic
stays in `internal/app/metrics`, see §6):

```go
// MetricsSettings is the persisted metrics: section. Zero value means
// "built-ins only" — the section never needs to exist.
type MetricsSettings struct {
    Views  map[string][]MetricView `yaml:"views,omitempty"`  // CFN type -> named views
    Custom map[string]MetricView   `yaml:"custom,omitempty"` // name -> view
}

type MetricView struct {
    Name      string        `yaml:"name,omitempty"` // ignored under custom: (the key names it)
    Namespace string        `yaml:"namespace,omitempty"`
    Range     string        `yaml:"range,omitempty"` // "1h"|"3h"|"24h"|"7d"
    Charts    []MetricChart `yaml:"charts"`
}

type MetricChart struct {
    Label      string            `yaml:"label,omitempty"`
    Namespace  string            `yaml:"namespace,omitempty"`
    Metric     string            `yaml:"metric"`
    Stat       string            `yaml:"stat"`
    Period     int32             `yaml:"period,omitempty"`
    Dimensions map[string]string `yaml:"dimensions,omitempty"`
}

// Config gains:
Metrics MetricsSettings `yaml:"metrics,omitempty"`
```

### Naming rationale

- `metrics:` over `dashboards:`: every existing surface says metrics
  (`keys.Map.Metrics`, the `metrics(...)` pane header, `specs/a1s.allium`
  `MetricsPane`, the package name). A "dashboard" suggests multi-resource
  layout composition, which this is not (one view = one batched call for one
  target).
- `views` reuses the established per-type-customization vocabulary
  (top-level `views:` for columns); `metrics.views` is unambiguous and
  matches the maintainer's own phrasing ("metric views ... for our types").
- No `layout:` key: `chart.Grid` already derives a legible layout from chart
  count (1 → full-width, 2-4 → 2 columns, rows = ⌈n/2⌉). A layout language
  is complexity with no current need; revisit only if >4-chart views are
  ever wanted (they shouldn't be — see cost guardrails, §7).

## 2. Merge Semantics And Validation

### Merge: named-view override + append, per type

Resolution happens once at startup (and is recomputed if config is mutated
in-app later — not in scope here):

1. Start from the embedded built-ins (`internal/config/defaults/metrics.yaml`
   parsed into `MetricsSettings`; every type carries one view named
   `default`).
2. For each type in the user's `metrics.views`: for each user view, if a
   built-in view of the same `name` exists for that type, REPLACE it wholly
   (no per-chart merging — same whole-entry-replacement granularity as the
   column `views:` section); otherwise APPEND it after the built-ins in
   declaration order.
3. A user view with `charts: []` REMOVES the same-named view (suppression).
   A type whose merged view list ends up empty is uncatalogued — `M` becomes
   the existing no-op-with-status-note.
4. `metrics.custom` does not merge with anything (there are no built-in
   custom views); it is validated and used as-is.

Why not replace-by-type or append-only: replace-by-type forces users to copy
all four built-in charts to add a fifth view; append-only gives no way to fix
a built-in chart you dislike. Named-view override gives both for the price of
one `name` field, and "the user's entry wins wholly when present, defaults
apply when absent" is exactly the `views:`/`keybindings:` posture.

### Validation rules

All produced by ONE function (`metrics.Resolve`, §6) so the warning and the
behavior cannot drift. Posture is the keybindings one — a partial or broken
section degrades chart-wise, never takes the app down:

| Condition | Action |
|---|---|
| view `name` empty/malformed token, or duplicate within a type | warn; first occurrence wins, later duplicates dropped |
| `charts` > 4 | warn; truncate to the first 4 |
| chart missing `metric` or `stat`, or no effective `namespace` | warn; drop the chart |
| `stat` outside `Average|Sum|Minimum|Maximum|SampleCount|pNN(.N)|tmNN(.N)` | warn; drop the chart — an invalid stat fails the ENTIRE batched GetMetricData server-side, which would also kill valid charts riding the same call |
| `period` < 60 or not a multiple of 60 | warn; drop the period override (chart keeps the ladder-derived period) |
| `range` not a ladder label | warn; ignore (open at 1h) |
| unknown `{token}` in a dimension value | warn; drop the chart |
| row token (`{identifier}` etc.) used in a `custom:` view | warn; drop the chart (no row exists to derive from) |
| custom view name colliding with nothing today | reserved-token check only (see §7 collisions) |

Where surfaced: `cmd/a1s/main.go`, immediately after the existing
`appkeys.Validate(cfg.Keybindings)` loop — one stderr line per warning,
printed before the alt-screen takes over. Embedded-defaults violations are a
build defect: a unit test asserts `Resolve(builtins, zero)` returns zero
warnings (replacing today's `init()` panic posture and `TestCatalogParses`).

## 3. Dimension Templating

A dimension value is a literal string with `{token}` substitution
(`strings.ReplaceAll` over the known tokens — composition like
`"prefix-{identifier}"` works for free). Tokens are the EXISTING derivation
recipes (`catalog.go` `deriveValue`) plus two scope tokens, and nothing else:

| Token | Resolves to | Available in |
|---|---|---|
| `{identifier}` | the row's primary identifier, verbatim | `views:` only |
| `{queue-name}` | last `/` segment of the identifier (SQS queue URL → QueueName) | `views:` only |
| `{arn-final-segment}` | last `:`/`/` segment of an ARN resource part (SNS TopicName) | `views:` only |
| `{ecs-cluster}` / `{ecs-service}` | cluster/service from the ECS identifier (`a|b` or ARN forms) | `views:` only |
| `{alb-id}` | `app/<name>/<id>` from the load-balancer ARN | `views:` only |
| `{region}` | row origin scope's region (`views:`) / active scope's region (`custom:`) | both |
| `{accountId}` | same scopes' account id | both |

Semantics preserved from today: a chart whose template cannot derive (recipe
returns not-ok, or substitutes to empty) is DROPPED from the batch and
reported in the pane's `Dropped` line — never queried bogus, never shown
empty. The recipes themselves do not move; they become the token
implementations.

Deliberately NOT offered (documented in CONFIGURATION.md):

- **Raw property paths** (`{props:Endpoint.Address}`): list rows are sparse —
  the detail JSON is prefetched lazily (the documented sparse-row contract),
  so a property-derived chart would appear or vanish depending on prefetch
  state at the moment `M` is pressed. Nondeterministic UX; revisit only with
  a "wait for detail" open path.
- **Math expressions** (GetMetricData `Expression`): a different feature with
  its own validation language; the `MetricQuery` seam doesn't carry it today.

## 4. In-App Behavior

### `M` on a row (type views)

- Gate: unchanged shape — `M` is live iff the merged catalog has ≥1 view for
  the row's type (`metricsAvailable` / `metricsHelpBindings` consult the
  catalog instance instead of the package map).
- Open: first view in merged order (built-in `default` first unless
  overridden/suppressed). Opening resolves getter/limiter/rate-key exactly as
  today (origin scope); the pane opens at the view's `range` rung (default
  1h).
- Multiple views: `tab` cycles forward, `shift+tab` backward (both free in
  the pane today — it binds only `r`, `[`, `]`, `esc`). A view change
  rebuilds the batch and reloads under a fresh generation, exactly like a
  range change. With one view, `tab` is a no-op and no view segment renders.
- Header grows a view segment when n > 1:
  `metrics(my-function)[1h] view:concurrency (2/3) · 4 charts`.
- No picker in v1: the merged list is small (built-in + a few user views);
  the `[`/`]`-style cycle matches the pane's minimalism. Revisit if users
  accumulate many views per type.

### `:metrics <name>` (custom views)

- One new `builtinCommand{name: "metrics"}` entry in
  `cmd/a1s/command_palette.go` — the single vocabulary site. Grammar mirrors
  `:theme`: bare `:metrics` (or the palette row) lists the configured custom
  view names in the status line; `:metrics payments-health` opens the pane on
  that view; unknown name → status error listing available names.
- Scope: the pane needs one region + credentials. Custom views run against
  the ACTIVE scope. If the active scope is a group, refuse with a status
  hint ("custom metric views need a region scope — switch scope first"):
  fanning one view out across members would break the spec's
  one-batched-call invariant and the single-target pane model. A per-view
  `scope:` pin is a plausible follow-up (it needs dangling-alias validation
  against the scope index) — out of v1.
- Pane reuse: same `PaneScreen`, `Target` shows the view name instead of a
  row identifier; `r`, `[`, `]`, `esc` behave identically; `tab` cycles
  nothing (a custom view is one view).
- Read-only mode: no interaction — GetMetricData is a read; `:metrics` works
  unconditionally, like `M` today.

## 5. Built-In Catalog, Embedding, And Seeding

One format, one loader:

- `internal/app/metrics/catalog.json` is DELETED. Its content moves to
  `internal/config/defaults/metrics.yaml`, written in exactly the
  `metrics.views` schema (each type one view named `default`; dimension
  recipes become `{token}` templates). Contributors PR YAML that is
  byte-compatible with what users hold in their config — the feature-d goal.
- The asset is embedded and parsed by the R4 defaults loader
  (`internal/config/defaults/` + `DefaultConfig()`); this feature must RIDE
  that loader, not add a second embed/parse path. If this lands before R4,
  the slice creates the `defaults/` directory and the minimal
  `//go:embed`+parse in `internal/config` (the pattern of
  `theme/skin.go:86`), which R4 then generalizes — no throwaway work.
- `config.DefaultMetrics() MetricsSettings` exposes the parsed built-ins for
  (a) `DefaultConfig()` seeding and (b) runtime merge input.

Seeding (the feature-d pattern, `recent-features-refactor-plan.md` §3d):

- **First launch** (no `config.yaml`): startup writes `DefaultConfig()` —
  which now includes the full `metrics:` section — to disk, so users can see
  and edit the catalog they actually run. (The first-launch write itself is
  R4 work; today `LoadConfig` returns defaults in memory only.)
- **`--reset-config`**: already writes `DefaultConfig()`
  (`reset_config.go:49`); it picks up the section with zero extra work.
- **Existing configs**: NO seeding, no silent merging-on-upgrade
  (seed-only-on-create — the accepted trust posture: a deleted entry must
  not reappear). This is safe precisely because runtime resolution is always
  `built-ins ← user section`: a config with no `metrics:` key, or with only
  some types present, gets full built-in behavior for everything it doesn't
  mention. The section never needs to exist.
- Consequence to document: a seeded config's `default` views shadow future
  built-in improvements for those types (the key is present, so it wins).
  `--reset-config` is the re-sync path; an explicit `:metrics-defaults diff`
  command is the future answer if demand appears — never implicit merging.

## 6. Implementation Seams And Slices

Ownership split:

- `internal/config` — persisted types (`MetricsSettings`, `MetricView`,
  `MetricChart`), the embedded default YAML + `DefaultMetrics()`,
  `DefaultConfig()` wiring. No metrics logic.
- `internal/app/metrics` — `Catalog` instance type replacing the package-level
  map: `metrics.Resolve(builtin, user config.MetricsSettings) (Catalog,
  []string)` owns merge + validation + template compilation;
  `Catalog.ViewsForType`, `Catalog.HasType`, `Catalog.Custom(name)`.
  (`metrics` importing `config` is the normal direction — config is a leaf.)
  `BuildBatch` generalizes to take a resolved view + optional row identifier
  + scope token values; per-chart pinned periods land here.
- `cmd/a1s` — composition root resolves the catalog once in `main.go`
  (surfacing warnings), threads it through `metrics.Options` into the
  component `Session`; `model_metrics.go` consults the catalog; the palette
  gains the `metrics` command; custom-view open resolves the active scope's
  getter via the existing `metricsGetterForScope`.

Ordered, commit-sized slices:

| # | Commit | Files (primary) | Size |
|---|---|---|---|
| 1 | `refactor(metrics): instance catalog over embedded YAML defaults` — convert catalog.json → `internal/config/defaults/metrics.yaml`; add config types + `DefaultMetrics()`; `metrics.Resolve` with empty user section; thread `Catalog` through `Options`/`Session`; behavior byte-identical | `internal/config/{config,defaults}.go`, `internal/config/defaults/metrics.yaml`, `internal/app/metrics/{catalog,component,query}.go`, `cmd/a1s/{model,model_metrics}.go`, `internal/testworld/generator_metrics.go` | M |
| 2 | `feat(config): metrics section with merge + startup validation` — named-view override/append/suppress; the validation table of §2; stderr warnings in `main.go`; `DefaultConfig()` seeds the section | `internal/app/metrics/catalog.go`, `internal/config/config.go`, `cmd/a1s/main.go` | M |
| 3 | `feat(metrics): template tokens for dimension values` — recipes become tokens, literal+token substitution, `{region}`/`{accountId}` resolved app-side at open (values passed into `OpenPane`) | `internal/app/metrics/{catalog,query,screen_pane}.go`, `cmd/a1s/model_metrics.go` | M |
| 4 | `feat(metrics): cycle between a type's views` — view list + index on the pane, `tab`/`shift+tab`, header segment, per-view `range` rung | `internal/app/metrics/{screen_pane,pane_view}.go` | S/M |
| 5 | `feat(palette): :metrics <name> opens custom views` — command entry, active-scope resolution + group refusal, target-less pane open, per-chart `period` pin | `cmd/a1s/{command_palette,model_metrics}.go`, `internal/app/metrics/{screen_pane,query}.go` | M |
| 6 | `feat(config): seed metrics defaults at first launch` — only if R4's first-launch write hasn't landed; otherwise this is already done by slices 1-2 + R4 | `internal/config/store.go` or R4's seam | S |
| 7 | `docs(config) + spec`: CONFIGURATION.md Metrics section; spec updates via allium:tend (see below) | `docs/CONFIGURATION.md`, `specs/a1s.allium` | S |

### Test strategy

- **Resolve/merge unit tests** (`internal/app/metrics`): table-driven —
  override, append, suppression, truncation, every validation warning, and
  the must-pass "embedded defaults resolve warning-free" pin (replaces
  `TestCatalogParses` / the init panic; keep `TestCatalogCoversExpectedTypes`
  over the merged result).
- **Template tests**: extend `query_test.go` — token substitution,
  composition, underivable-drop parity with today's recipes, scope tokens.
- **Config round-trip**: extend `internal/config` round-trip/property tests
  (`config_property_test.go` precedent) with the new section; yaml key-case
  preservation for type names.
- **Golden charts via testworld**: the deterministic GetMetricData mock
  (`internal/testworld/mock_metrics.go` serves series as a pure function of
  query ids) already makes pane frames golden-testable. Extend the generator
  to stamp a `metrics:` section into the world's config and the oracle
  (`generator_metrics.go`) to record merged per-view chart labels + custom
  view names; add goldens for: user-overridden default view, tab cycle
  header, custom view open, group-scope refusal status.
- **Startup warnings**: assert the stderr lines for a deliberately broken
  section (the `appkeys.Validate` test shape).
- Optional: a Bombadil property over view cycling (pane header view index
  stays within bounds across tab/range/refresh interleavings).

### Spec implications (note only — edit via allium:tend in slice 7)

- `metrics_catalogued_type(...)` becomes a predicate over the MERGED catalog
  (built-ins + config), not "~10 popular ones" — guidance text updates in
  `OpenResourceMetrics`.
- `MetricsPaneOpened` gains the opened view's identity; new rule
  `CycleMetricsView(operator, direction)` (ensures `MetricsPaneReloaded`,
  same fresh-generation guidance as `ChangeMetricsRange`).
- New rule `OpenCustomMetricsView(operator, name)` requiring an active
  region scope and a configured view of that name.
- `MetricsPane` surface exposes the view name/count segment.
- A config-side entity for the persisted section (sibling of the
  `ColumnPreference` precedent) with the merge/suppression rules as
  invariants.
- `CloudWatchMetricsApi` invariants are PRESERVED untouched —
  `MetricsLoadIsOneBatchedCall` and `MetricReadsAreWindowBounded` are design
  constraints this feature must keep (≤4 queries, one call, bounded window).

## 7. Risks And Cautions

- **Cost guardrails**: GetMetricData bills per metric requested (~$0.01 per
  1,000). The hard 4-chart cap per view keeps every pane load ≤4 metrics in
  ONE call; loads are strictly user-initiated (open, `r`, range, view
  cycle), there is no auto-refresh/follow, and the shared per
  credential+region `KeyedLimiter` (5/s, burst 1) already paces. Do not add
  view prefetch ("load all views on open") or a follow mode here — that is
  where config-driven metrics get expensive. Validation truncating >4 charts
  is a cost guardrail, not just a layout one.
- **Batch limits**: irrelevant at ≤4 (the API allows 500 queries/call), but
  the one-call invariant must survive multi-view: cycling loads ONLY the
  visible view. Per-chart `period` pins interact with CloudWatch retention
  coarsening (>63-day-old data exists only at 1h resolution) — floor 60s,
  multiples of 60, and document that long ranges with small pinned periods
  return sparse tails.
- **Whole-batch failure coupling**: one bad query (bogus stat/namespace
  typo) fails the entire GetMetricData call, taking valid charts with it.
  Validation drops what it can pre-flight, but namespace/metric typos are
  not statically checkable — the pane's existing error state shows the AWS
  error verbatim; CONFIGURATION.md should say "a typo in one chart blanks
  the whole view, read the pane error".
- **Naming collisions**: (a) the new `metrics` first-token command joins the
  reserved palette namespace (`builtinCommandAliases`) — an existing user
  `resourceTypeAliases` entry named `metrics` would start shadow-conflicting;
  the existing `ScopeIndex` validation surfaces it, and no built-in default
  alias uses the word (checked `defaults.go`). Pre-release acceptable; call
  it out in the changelog. (b) Per-type view names colliding with `default`
  is the override MECHANISM, not an error — document prominently. (c) Custom
  view names are a new flat namespace; token-shape validation only.
- **Seeded staleness / trust**: seeding the full catalog means seeded users'
  per-type `default` views freeze at seed time (§5). This is the accepted
  feature-d posture (persisted file authoritative; `--reset-config`
  re-syncs), but it is the one place this design trades upgrade freshness
  for editability — the alternative (seed nothing, overlay only) was
  rejected because the maintainer explicitly wants the current views visible
  in config.
- **Schema versioning**: the section is additive under config version 3;
  yaml.v3's lenient decode ignores unknown keys, so older binaries reading a
  newer section degrade to built-ins rather than erroring, and future shape
  breaks ride the existing global version gate (`unsupportedConfigVersionError`).
  Keep "zero value = built-ins" true forever — it is what makes the section
  safely optional.
- **Concurrency with in-app config mutation**: nothing here writes config
  (the section is hand-edited in v1); if a later feature edits views in-app
  (the feature-c alias-editing pattern), the catalog instance must be
  re-resolved on `ApplyConfigMutation` — design the `Catalog` as cheap to
  rebuild (it is: ~tens of entries).

## Rejected Options

- `dashboards:` top-level name; two top-level sections (`metrics:` +
  `dashboards:`): one concept, one key; the sub-maps split row-bound from
  free-standing cleanly.
- `layout:` / grid-shape keys: `chart.Grid`'s derived layout covers 1..4;
  a layout language invites >4-chart views and the cost/legibility problems
  that follow.
- Per-chart merge within a named view: whole-view replacement is the
  established granularity (`views:` columns) and keeps "what will I see"
  answerable by reading one config entry.
- Property-path dimension tokens and math expressions: deferred with
  reasons (§3).
- Group-scope fan-out for custom views; per-view `scope:` pins: break the
  one-batched-call model / need dangling-ref validation; both are honest
  follow-ups, not v1.
- Keeping `catalog.json` alongside the config schema (two formats): the
  catalog is hand-curated and small; one schema means contributors and users
  edit the same shape. (The GENERATED `internal/refs` catalog stays embedded
  JSON per the refactor plan's caution — that reasoning does not apply
  here.)
- Implicit default-merging into existing configs on upgrade: trust
  violation per the feature-d decision; `--reset-config` (and a possible
  future explicit diff command) is the re-sync path.
