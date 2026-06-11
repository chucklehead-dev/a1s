# Related References Overlay

Code: `cmd/a1s/screen_related.go` (overlay `overlayRelated`), extraction in
`internal/refs`.

`relatedScreen` is a read-only table of the populated inter-resource
references for one resource: the embedded relationship catalog
(`internal/refs/catalog.json`, see `tools/refs/README.md` for provenance)
applied to the resource's detail Properties JSON. Columns are Field, Target
Type, and Identifier; arrays fan out to one row per value with the concrete
index in the Field path.

It renders as a CENTERED MODAL (`overlayRenderCenteredModal`, the column
picker's pattern): the modal frame carries the "Related references" title
while the body border keeps the title of whatever the modal covers — the
list, the open detail, or (when chaining) the peek, which `shellBody`
composes as the modal's backdrop. The breadcrumb shows `<related>` as the
trailing crumb, REPLACING the detail's `<yaml>` crumb; the full crumb
semantics, including peek chains, live in [peek.md](peek.md).

## Opening

`o` from the resource list (selected row) or the resource detail view (open
resource). A cached detail — including a cached empty detail — extracts
immediately; otherwise the overlay opens in a loading state and a priority
detail fetch populates it when the result lands. The detail-ready hook in
`handleResourceDetailReady` guards by row ref (and stamp type) under the
standard generation stale guard, so a superseded or foreign result never
paints the table. A fetch failure renders in-body, like the detail screen's
error state.

`o` is a literal hotkey (help-modelled by `keys.RelatedRefs`), suppressed
while a text entry or filter is focused, and dispatched only from the
list/detail browser block — the context table's credentials-mode `o`
(sso-role/new) is a different screen and cannot collide.

## Jumpability

Rows whose catalogued reference is the target type's CloudControl primary
identifier are jumpable. Rows whose ARN value provably EMBEDS the primary
identifier are jumpable via derivation: the catalog's `arn-final-segment`
recipe (granted per verified target ARN format, see `tools/refs/README.md`)
is applied at modal-population time, so the row shows the DERIVED identifier
— `role/path/AdminRole` becomes `AdminRole` — and the peek fetches by it.
Everything else — an annotated non-primary path, a compound primary
identifier, an ARN for a non-allowlisted target, or a value the recipe
cannot parse — renders dimmed with a `(secondary key)` marker and is not
jumpable: CloudControl fetches by primary identifier only.

Empty state: `no populated references`.

## Boundaries

This overlay is read-only over the embedded catalog plus already-fetched (or
priority-fetched) detail JSON. It must not mutate the browse target, scope
state, or rows; jump navigation (enter on a jumpable row) opens a
[peek](peek.md) and is owned by the peek machinery, not this table. Enter on
a secondary-key row sets a status notice and stays put. When the overlay was
opened from a peek (chaining), esc returns to that peek instead of closing
the overlay layer.

## Tests

`cmd/a1s/screen_related_test.go` covers dispatch from list/detail, text-entry
suppression, the context-table non-collision, cache-hit extraction, the
priority-fetch populate path with stale-drop, the empty state, the in-body
fetch error, and esc teardown. Extraction shapes (scalar/array
fan-out/secondary-key/empty) are covered in `internal/refs/extract_test.go`.
