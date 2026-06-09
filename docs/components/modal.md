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

The shared error modal is an app-level caller of this component. Error modal
content should be self-contained: title, operation, resource type when known,
scope/identity/region context, affected identifier or path when known, formatted
SDK/error reason, and the close keys.
