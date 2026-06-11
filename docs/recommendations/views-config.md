# Views Config: k9s-Compatible Custom Views (2026-06-11)

Proposed design for replacing the bare `columns:` map in `config.yaml` with a
k9s-style `views:` section that owns per-resource-type column selection,
`tag:Key` tag columns, and a persisted local sort. This is a recommendations
document: it records the researched k9s conventions, the audit of today's
bespoke config, and the schema the implementation slices follow.

Status: implemented. Landed: the `views:` schema (replacing the columns
map), local sorting (digit keys, 3-state cycle, header indicator,
`sortColumn` persistence/restore), and tag columns (`tag:Key` rendering from
both Tags shapes + the column picker's `t` form). Current-state docs:
`docs/CONFIGURATION.md` (Views), `docs/screens/resource-list.md`,
`docs/screens/columns.md`.

## Source And Scope

- k9s custom views: <https://k9scli.io/topics/columns/> (`views.yaml`)
- k9s aliases: <https://k9scli.io/topics/aliases/> (`aliases.yaml`)
- a1s config audit: `internal/config/config.go`, `cmd/a1s/model_scope.go`
  (`applyColumns`, `columnsForType`, `defaultColumns`),
  `internal/app/browse/` (list projection, column picker), `docs/CONFIGURATION.md`.

## What k9s Does

`$XDG_CONFIG_HOME/k9s/views.yaml` holds a top-level `views:` map keyed by GVR
(e.g. `v1/pods`). Each entry is a view definition:

```yaml
views:
  v1/pods:
    sortColumn: AGE:asc
    columns:
      - AGE
      - NAMESPACE|WR
      - ZORG:.metadata.labels.fred\.io\.kubernetes\.blee
      - NAME
```

- `columns` is an ordered list. Entries are
  `NAME<:json-parse-expression><|attributes>`; attributes flag time/number
  typing, wide/hide visibility, and alignment.
- `sortColumn: COLUMNNAME:direction` persists the table sort, direction `asc`
  or `desc`.
- Custom data is pulled by a JSON-path expression after the column name.

`aliases.yaml` is a flat `aliases:` map from short token to GVR or command.
a1s already mirrors this shape as `resourceTypeAliases` in `config.yaml`
(alias token → CloudFormation type name); no change recommended there — the
name is kept because a1s also has a separate scope-alias namespace, and the
single-config-file layout is deliberate (see Rejected Options).

## Audit: Today's Bespoke-ness

- `columns: map[type][]string` (`internal/config/config.go`) is a bare map
  with no room for per-type view attributes. Adding sort persistence would
  have meant a parallel `sorts:` map — exactly the bespoke drift the k9s
  `views:` shape avoids.
- No sort exists at all: rows render in arrival (page) order only.
- No way to surface tag values as columns; `Tags` renders as one JSON-ish
  blob cell (it is in `defaultColumns` today).
- The column vocabulary is CloudFormation property names (`Arn`,
  `BucketName`) plus the synthetic origin metadata columns
  (`AccountID`/`Region` from `browse.MetadataColumns`); k9s uses display-name
  headers. Property names stay — they are the real schema vocabulary
  (`props.ParseSchemaProperties`) and what the column picker already shows.
- Theming: the in-flight theming work adopts the k9s `skin:` naming for the
  palette. `views:` carries no colors or styles; skin and views stay disjoint
  top-level keys, matching k9s (skins and views are separate files there).

## Proposed Schema

`views:` replaces `columns:` in `config.yaml` (pre-release schema break, no
migration; an old `columns:` key is simply ignored on load). Keys are
CloudFormation type names — a1s's analog of the GVR — preserved verbatim by
yaml.v3 (the reason this package avoids viper).

```yaml
views:
  AWS::S3::Bucket:
    columns:
      - Arn
      - tag:Team
      - Region
    sortColumn: Arn:asc
  AWS::EC2::Instance:
    columns:
      - InstanceType
      - tag:Name
      - State
```

Go shape in `internal/config`:

```go
// View is one resource type's table definition, k9s views.yaml style.
type View struct {
    // Columns is the ordered display column selection. Entries are
    // CloudFormation property names, the synthetic origin metadata columns
    // (AccountID, Region), or tag columns ("tag:Key").
    Columns []string `yaml:"columns,omitempty"`
    // SortColumn persists the local table sort as "Column:asc" or
    // "Column:desc" (k9s syntax over a1s column names). Empty means arrival
    // order.
    SortColumn string `yaml:"sortColumn,omitempty"`
}

// Views map[type name]View, replacing the former Columns map.
Views map[string]View `yaml:"views,omitempty"`
```

### Column entries

- Plain entries are property names resolved exactly as today
  (`props.ParsePropsKeys`: case-insensitive top-level lookup, then nested).
- `AccountID` / `Region` remain the synthetic origin metadata columns.
- `tag:Key` renders the value of tag `Key`, read from the resource's `Tags`
  property in the detail JSON. Both CloudFormation tag shapes are handled:
  the `[{"Key": "...", "Value": "..."}]` list form and the `{"Key":
  "Value"}` map form. Tag keys are matched case-sensitively (AWS tag keys
  are case-sensitive). Like ARN, tag cells are sparse until detail lands —
  `ListResources` rows usually lack `Tags`, so a selected tag column makes
  the type detail-prefetch-eligible via `browse.PrefetchNeeded`.
- `Identifier` stays implicit and pinned first; it is never persisted in
  `columns` (unchanged from today's picker contract).
- k9s `|`-attribute flags and JSON-path expressions are NOT adopted (see
  Rejected Options); `tag:Key` is the one extraction form.

### sortColumn

- Syntax: `<column>:<direction>`, direction `asc` or `desc` — the k9s
  `sortColumn: NAME:asc` syntax with a1s column names in place of k9s
  header names. The direction is the LAST colon-separated segment, so tag
  columns compose: `sortColumn: tag:Team:desc`.
- The column may be `Identifier`, any selected property column, a metadata
  column, or a `tag:Key` column.
- Absent/empty means arrival order (the pre-sort baseline). The 3-state key
  cycle persists this by deleting the field.
- An unparseable value or a column not in the current selection is ignored
  (arrival order) rather than an error — same fall-back-to-default posture
  as theme/fetch settings.

### Sorting semantics (slice 3)

- Plain digit keys `1`–`9` and `0` (the 10th) pick the sort column by its
  position among the VISIBLE columns of the current window: `1` is
  Identifier, `2` the first data column in view, etc. The mark column never
  counts. Digits are already free: they are single-character keys gated by
  `textEntryFocused()` and unused on the resource list.
- Pressing the digit of the already-sorted column cycles
  asc → desc → clear (back to arrival order). A different digit starts that
  column at asc.
- The sort is a STABLE permutation applied at projection time (between
  filtering and display, alongside `filteredRowIndexes`): the underlying
  arrival-ordered `IDs`/`Rows`/`ListProps` arrays and the `IDIndex`/
  `RefIndex` maps are never reordered, so detail patching, marks, and
  "clear" are untouched. Re-applied as each page lands and as detail
  patches change cell values.
- Comparison: numeric when both cells parse as numbers, else
  case-insensitive lexicographic; empty cells sort last in both directions
  (sparse detail columns stay out of the way).
- The header shows `↑`/`↓` appended to the sorted column's title.
- Persisted into the active type's `views:` entry on every cycle change;
  restored when the view opens (`startResourceList`).

### Defaulting

A type with no `views:` entry uses the built-in default columns (unchanged
behavior, unchanged `defaultColumns` membership) and arrival order. An entry
with `columns` set but no `sortColumn` is valid, as is the reverse.

## What Changes Vs Today, And Why It Is k9s-Familiar

- `columns: {type: [cols]}` → `views: {type: {columns: [...], sortColumn:
  ...}}`. A k9s user pointed at `config.yaml` recognizes the `views:` block
  immediately: same top-level key as `views.yaml`, same per-resource nesting,
  same `columns` list, same `sortColumn: NAME:asc` syntax.
- Readers move from `m.cfg.Columns[type]` to a `View` lookup:
  `cmd/a1s/model_scope.go` (`columnsForType`, `applyColumns`),
  `cmd/a1s/model.go` (nil-map init), `internal/testworld/generator.go`, the
  `internal/config` round-trip/property tests, the `ColumnPreference`
  entity + `ChooseResourceColumns` rule in `specs/a1s.allium`, and
  `docs/CONFIGURATION.md`.
- New capability, not just renaming: per-type persisted sort and tag
  columns hang off the same entry instead of new top-level maps.
- Aliases stay as they are: `resourceTypeAliases` already matches the k9s
  `aliases:` map shape (token → resource id), differing only in living
  inside `config.yaml` and in CloudFormation naming.

## Rejected Options

- Separate `views.yaml` file (k9s layout): a1s deliberately splits config by
  SENSITIVITY only (`config.yaml` / `credentials.yaml`,
  `docs/CONFIGURATION.md`). A third file buys nothing; the k9s-familiar part
  is the `views:` key shape, not the filename.
- k9s `|` column attribute flags (`|T`, `|N`, `|W`, `|H`, alignment): a1s
  has no wide mode and types/aligns cells uniformly; the sort comparator
  sniffs numbers instead of requiring `|N`. Revisit only if a real need for
  per-column typing appears.
- k9s JSON-path custom columns (`NAME:.metadata.labels.x`): the only
  concrete need is tags; `tag:Key` covers it without importing a path
  language. `props.lookupKey` already does nested lookup for plain names.
- GVR-style keys (`s3/buckets`): CloudFormation type names are the native
  resource vocabulary everywhere else in a1s (aliases map TO them, schema
  cache keys use them). Aliasing GVR-ish keys onto types would be new
  bespoke-ness, not less.
- Migrating old `columns:` entries into `views:`: pre-release, no installed
  base to migrate; the v3 posture is already "fail clear / reset", and a
  silently-ignored stale key is acceptable for a pre-release break. No
  config version bump: the v3 marker tracks the scope model, which is
  untouched.
- Renaming `resourceTypeAliases` to `aliases`: ambiguous against scope
  aliases, and the alias TABLE/commands already say "aliases" where it
  matters in the UI.

## Verification Performed

- Fetched and quoted the k9s views/aliases formats from k9scli.io
  (2026-06-11).
- Read every non-test reader of `Config.Columns` (grep over `cmd/` and
  `internal/`): `cmd/a1s/model.go`, `cmd/a1s/model_scope.go`,
  `internal/testworld/generator.go`, plus tests
  (`internal/config/config_test.go`, `cmd/a1s/config_test.go`,
  `cmd/a1s/screen_columns_test.go`, `cmd/a1s/column_picker_property_test.go`).
- Confirmed digit keys are unbound on the resource list and gated by
  `textEntryFocused()` for single-character hotkeys.
- Confirmed `Tags` is absent from typical `ListResources` rows (sparse-row
  contract in `docs/ARCHITECTURE.md`), so tag columns ride the existing
  detail-prefetch classification.
