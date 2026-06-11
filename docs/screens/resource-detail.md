# Resource Detail Screen

Code: `cmd/a1s/screen_resourcedetail.go`

`browse.DetailScreen` (internal/app/browse) shows one resource's pretty-printed properties in a
viewport. It is opened from the resource list and can render from cached detail
or from a priority detail fetch.

## Ownership

- Stores the open resource reference and viewport state.
- Shows loading, content, empty-property fallback, or detail-fetch errors.
- Renders raw Properties JSON through `ShowJSON`/`ShowJSONRef`
  (`props.PropertiesToDisplayYAML`), the render seam shared with peeks.
  String values embedding IAM policy documents — URL-encoded (RFC 3986, up
  to twice), JSON-string-wrapped, or plain minified JSON — expand into
  indented YAML blocks. The match rule is conservative: every decode round
  must fully succeed and the result must be a JSON object with a `Statement`
  member; anything else (non-policy JSON, malformed escapes, truncated
  documents) renders byte-for-byte like the plain YAML path. The expansion
  is render-time only: the fetch cache, edit seeds, exports, and peek
  chaining always consume the untransformed JSON.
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
  another resource) clears the search. The search runs over the RENDERED
  text, so it matches decoded policy content that never appears in the raw
  encoded string.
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
