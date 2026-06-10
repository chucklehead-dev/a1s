# Resource Detail Screen

Code: `cmd/a1s/screen_resourcedetail.go`

`browse.DetailScreen` (internal/app/browse) shows one resource's pretty-printed properties in a
viewport. It is opened from the resource list and can render from cached detail
or from a priority detail fetch.

## Ownership

- Stores the open resource reference and viewport state.
- Shows loading, content, empty-property fallback, or detail-fetch errors.
- Handles local scrolling, back navigation, and refresh for the open resource.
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
