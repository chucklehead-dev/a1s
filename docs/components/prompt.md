# Prompt Component

Package: `internal/tui/prompt`

`prompt.Model` is a single-line text prompt with an inline completion cursor. It
does not render a dropdown or own command semantics.

## Responsibilities

- Own text input focus, value, width, and cursor placement.
- Store ordered completion candidates supplied by the caller.
- Show the untyped suffix of the current completion as ghost text.
- Cycle completions with up/down without changing typed text.
- Accept the current completion with tab.
- Emit submit and cancel events for the caller to interpret.

## Caller Responsibilities

Screens own completion candidate construction, command grammar, target
activation, status messages, and all `tea.Cmd` effects. The prompt must not know
about built-in command names, resource types, scope aliases, or config state.

Current consumer: `cmd/a1s/screen_resourcetype.go`.
