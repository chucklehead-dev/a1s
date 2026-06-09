# Modal Component

Package: `internal/tui/modal`

`modal` renders bounded bordered modal boxes. It is layout-only: callers own the
modal body, validation, focus state, and all submit/cancel behavior.

## Responsibilities

- Render a bordered modal from a title/body/size spec.
- Honor the caller-provided border color.

## Caller Responsibilities

Screens decide when a workflow is modal, what title/body to show, and how keys
map to actions. `cmd/a1s/modal_view.go` adapts the reusable component to the app
by choosing a bounded width, height, and horizontal centering.
