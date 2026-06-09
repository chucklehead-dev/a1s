# Error Modal Overlay

Code: `cmd/a1s/screen_error_modal.go`

`errorModalScreen` is the read-only overlay for actionable failures that need
more space than the footer can provide.

## Ownership

- Stores the modal title, contextual fields, formatted reason, and measured
  modal size.
- Renders a bounded modal over the current screen through `cmd/a1s/modal_view.go`.
- Closes on `esc` or `enter`.
- Suppresses footer status text while the modal is active.

## Boundaries

Root-model handlers decide when a failure should open this overlay. The screen
does not classify SDK errors, start retries, mutate AWS state, or decide recovery
policy. Error fields should include the operation, resource type, scope or cache
key, credential identity, region, affected identifier or path when known, and
the formatted SDK/error reason.

Grouped listing failures and delete-batch failures keep their specialized
overlays because those workflows need tables, retry/continue choices, or
batch-scoped ignore state.

## Tests

Use screen-specific tests plus `TestViews/list/error` when changing error-modal
content, close behavior, or overlay routing.
