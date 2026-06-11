# Prompt Component

Package: `internal/tui/prompt`

`prompt.Model` is a single-line text prompt with an inline completion cursor
and a per-session submit history. It does not render a dropdown or own command
semantics.

## Responsibilities

- Own text input focus, value, width, and cursor placement.
- Store ordered completion candidates supplied by the caller.
- Show the untyped suffix of the current completion as ghost text.
- Cycle completions with up/down without changing typed text.
- Accept the current completion with tab.
- Emit submit and cancel events for the caller to interpret.
- Keep the entries recorded via `RecordHistory` (in-memory only, consecutive
  duplicates dropped, capped at 50) and recall them with up/down — but only
  when recall starts from an EMPTY input. A non-empty input keeps completion
  cycling on up/down. Once recall is active it owns up/down until the user
  edits the text, submits, cancels, or steps past the newest entry (which
  restores the empty input). Recall emits `EventRecallHistory` so callers can
  refresh completions for the recalled text.

## Caller Responsibilities

Screens own completion candidate construction, command grammar, target
activation, status messages, and all `tea.Cmd` effects — including WHEN a
submission is recorded into history (`RecordHistory`); the component never
records on its own. The prompt must not know about built-in command names,
resource types, scope aliases, or config state. History is per-session: it is
never persisted.

Current consumers: `cmd/a1s/screen_resourcetype.go` (records every non-empty
`:` submission), `internal/app/browse/screen_filter.go`.
