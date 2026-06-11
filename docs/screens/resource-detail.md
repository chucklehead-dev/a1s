# Resource Detail Screen

Code: `cmd/a1s/screen_resourcedetail.go`

`browse.DetailScreen` (internal/app/browse) shows one resource's pretty-printed properties in a
viewport. It is opened from the resource list and can render from cached detail
or from a priority detail fetch.

## Ownership

- Stores the open resource reference and viewport state.
- Shows loading, content, empty-property fallback, or detail-fetch errors.
- Handles local scrolling, back navigation, and refresh for the open resource.
- Owns the inline `/` search (`browse/screen_detail_search.go`): a
  case-insensitive substring search over the shown text. `/` opens a search
  bar under the identifier header and focuses the query input; every edit
  re-runs the search live, highlights all occurrences through the viewport's
  own highlight support, and jumps to the first match. Enter commits the
  query; `n`/`N` then step to the next/previous match (wrapping, scrolling
  the match into view) while the bar shows a `current/total` counter — or
  `no matches`. Esc clears the search first; back navigation needs a second
  esc. While the query input is focused, typed characters are kept away from
  global single-char hotkeys (`textEntryFocused`). New content (refresh,
  another resource) clears the search.
- Renders in the shared shell with `<resource type> <yaml>` breadcrumbs and a
  frame title of `YAML(region-scope-alias/identifier)`.

## Boundaries

Detail fetch results are handled by root `Update`, which calls `showRef` or
`showErrorRef` only for the active resource. The screen avoids resetting scroll
or replacing loaded content when duplicate priority/background detail results
arrive. Active detail-load failures also open the shared error modal with
`GetResource`, type, scope, identity, region, identifier, and the formatted SDK
reason so the actionable error is not constrained to the footer.

## Tests

Use detail tests and golden files when changing loaded, loading, error, or empty
detail rendering.
