# Resource Type Screen

Code:

- `cmd/a1s/screen_resourcetype.go`
- `cmd/a1s/resource_type_match.go`
- `cmd/a1s/command_palette.go`

`resourceTypeScreen` is both the full-screen command prompt and the `:`
command/resource-type overlay. The visible surface is `internal/tui/prompt`: a
single-line bordered prompt with inline completion and no dropdown/filter list.
Command/resource candidates are stored as app-local items and matched without a
hidden palette/list model. First-token completion and selection use a ranked
order: command title prefix matches, command/resource alias prefix matches,
fuzzy matches against the rightmost resource type segment, then fuzzy matches
against the full resource type name. Matches within a rank are sorted
deterministically rather than by fuzzy score.

## Ownership

- Loads resource types for the active scope, using the session type cache when
  possible.
- Shows built-in commands when no active browse target is complete.
- Opens already focused for type-ahead after a scope-table target selection
  when the selected target has no resource type yet. That entry path loads types
  for the newly selected scope before selection.
- Cycles inline completions with up/down without mutating typed text.
- Accepts the current inline completion with tab.
- Submits exact prompt text with enter; an empty prompt selects the first
  current candidate for compatibility with existing command routes.
- When opened as the `:` overlay, the prompt is layered above the current screen
  and the underlying table/detail body remains visible.
- Uses `command_palette.go` to build built-in command items and resolve typed
  command text into command, target-switch, or error intents.
- Resolves built-in commands, resource type names, resource-type aliases, and
  second-token region/group scope aliases. Built-in command titles and aliases
  intentionally win over resource-type aliases for a single typed token; typing
  `q` selects the `q!` quit command as the best command-title prefix match.
- Creates resource-type aliases with `alias <alias> <resource-type-or-alias>`.
  When the prompt is opened over a resource list, `alias <alias>` defaults to the
  current table resource type.
- Applies the selected type and starts the resource list.

## Boundaries

`internal/tui/prompt` owns prompt-local input and completion events.
`command_palette.go` owns the pure command catalog and grammar.
`resource_type_match.go` owns candidate projection, fuzzy matching, completion
ranking, and selected-item resolution. `screen_resourcetype.go` owns type
loading, target activation, overlay opening, status messages, and stale-result
guards.

## Tests

Use `screen_resourcetype_test.go`, command grammar tests, and golden overlay
tests when changing command matching or picker rendering.
