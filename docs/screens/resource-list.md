# Resource List Screen

Code:

- `cmd/a1s/screen_resourcelist.go`
- `cmd/a1s/resource_list_rows.go`
- `cmd/a1s/resource_list_projection.go`
- `cmd/a1s/resource_list_loading.go`

`browse.ListScreen` (internal/app/browse) is the main resource browser table. It shows paged
`ListResources` rows, patches sparse rows with fetched detail, caches raw page
data for session restores, and tracks row origins for grouped browsing.

## Ownership

- `screen_resourcelist.go` owns screen lifecycle, sizing, update routing, detail
  opening, help, and view composition.
- `resource_list_rows.go` owns row identifiers, origin scopes, rendered rows,
  selected columns, metadata columns, mark cells, row keys, and detail patching.
- `resource_list_projection.go` owns table column projection, pinned mark and
  identifier columns, horizontal pan/window math, visible-column filtering,
  match counts, and projected table rows.
- `resource_list_loading.go` owns session restore/cache, page append, stale page
  guards, pagination fill, and detail prefetch decisions.
- Uses `internal/tui/tableview` for the table, cursor, selected row key, and
  marked-row state.
- Restores list rows from session cache by re-deriving rendered cells from live
  detail cache.
- Opens detail/YAML, loads more pages, refreshes, marks rows, and starts
  row-scoped delete/edit/create workflows through root-model helpers.
- Splits help placement: movement, selection/back, command palette, mark/range,
  clear-mark, horizontal scroll, and resource-filter keys stay in the footer,
  while refresh, columns, prefetch, save/export, create, edit, delete, and YAML
  actions render in the header.

## Boundaries

Rows and caches are keyed by browse scope plus type. In group views, edit/delete
targets come from the selected or marked row's origin `RegionScope`, not
from the active group as a whole.

Group views surface row origin as normal selected columns: `AccountID` and
`Region` are included by default ahead of the resource property columns. The
same metadata columns are available in the column picker for a single
`RegionScope`, where they are optional like any other selected column.

Keep origin metadata in the selected-column path. Do not reintroduce a separate
group-only table prefix: row shape, mark columns, shown-column export, and the
property-based table invariants all assume `Identifier` plus `resourceList.cols`
is the rendered data shape. When parsing CloudControl `Properties` or deciding
whether detail prefetch is needed, filter synthetic metadata columns out first;
`AccountID` and `Region` come from row origin, not resource JSON.

Detail prefetch uses the same origin information in group views. When a selected
column needs full resource detail, queued detail requests carry the row's origin
scope, getter, and credential/region rate bucket instead of using the active
group as a client.

The table renders selected properties through a horizontal column window. The
mark column, when present, and `Identifier` remain pinned. `h` or `left` pans
left; `l` or `right` pans right by one complete scrollable column. Panning can
hide a column even when all selected columns would otherwise fit, so the
remaining visible columns widen to use the freed space. Panning is presentational
only: full rows, selected-column order, marking, detail patching, and export
still use the complete logical row.

`/` opens a prompt-only filter overlay in the shell prompt slot. The prompt line
is prefixed with `🍖/`; the resource table remains visible underneath and the
prompt border switches to the light filter frame color. Typed filter text is
applied after a short debounce and matches case-insensitively against the
currently visible table columns only. The mark column is ignored; `Identifier`
and the horizontally active selected columns participate. Changing the
horizontal column window re-applies the committed filter to the new visible
column set.

The filter query carries a small mode grammar (`browse/filter_match.go`,
single parse site). A leading `!` inverts the row match — `!X` shows exactly
the complement of `X` over the same rows. The remainder selects the mode:
`re:` is a case-insensitive regex (chosen over a k9s-style leading `/` so the
mode marker cannot collide with the overlay's own open key); `~` is a fuzzy
subsequence match (pattern runes must appear in a cell in order, not
necessarily adjacent); everything else is the original case-insensitive
substring. While a `re:` pattern does not compile, the filter is inert — all
rows stay visible — and the compile error shows in the global status until
the pattern becomes valid.

Submitted filter queries are recorded into a per-session history (consecutive
duplicates dropped, capped at 50, never persisted) and recalled with up/down
while the filter input is empty; a recalled query previews live through the
same debounce as typing.

The shell title for the table includes the short resource type, optional scope,
and a bracketed loaded-row count. Selected rows use the shared app table style
with reverse video, so row highlighting stays consistent with the credential,
scope, alias, and modal tables. While a filter is active, the title count is the
matching row count and a light-background `</filter>` badge follows the count.

Failed single-scope `ListResources` page loads open the shared error modal over
the current table instead of replacing the table body or writing the full error
into the footer. The modal includes the CloudControl operation, resource type,
scope alias/cache key, credential identity, region, and formatted SDK error
reason. Grouped browsing is different: each failed member scope is accumulated
for the grouped-errors overlay while successful member scopes continue to render
rows in the table.

## Tests

Use `resource_list_property_test.go`, `resource_marks_test.go`,
`screen_resourcelist_test.go`, and list golden files when changing table shape,
marking, pagination, restore, or sparse-row behavior.
