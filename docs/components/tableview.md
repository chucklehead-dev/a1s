# Tableview Component

Package: `internal/tui/tableview`

`tableview.Model[K]` wraps `bubbles/table.Model` with optional row keys and
selection marks. It exists to keep table shape replacement and keyed selection
consistent across screens.

## Responsibilities

- Delegate table update and rendering to `bubbles/table`.
- Store row keys parallel to rendered rows.
- Expose the selected key at the current cursor.
- Provide current-row toggle, range mark, clear, count, and ordered-mark helpers.
- Return marked keys in row order, or the selected key when no current row is
  marked, for workflows where marks define action scope.
- Replace columns, rows, and keys safely with `SetData`.
- Replace columns and rows safely on raw `bubbles/table` instances with
  `ReplaceData`.

## Safe Replacement

`SetData` preserves the existing viewport when only row content changes. When
the column shape changes, it clears table rows before changing columns, then
installs the new rows and reclamps the cursor through table movement from the
top so the viewport follows the selected row after data replacement. Empty
replacements reset the raw table viewport to the top so modal/table flows do not
inherit a stale scroll window before their first rows arrive. This ordering
protects against the row/column mismatch panic that can occur when a table
redraws stale rows against a new column shape.

Use `SetUnkeyedData` for tables that need the safe row/column ordering but do
not have stable row keys.

Use `ReplaceData` for screens that intentionally keep raw `bubbles/table` state
but still need the safe replacement ordering.

## Caller Responsibilities

Callers build columns, rows, and keys. They supply selectable predicates for
rows that can become action targets, and they own semantic actions against the
returned keys, persistence, AWS calls, status messages, and screen transitions.

## Current Consumers

- `cmd/a1s/screen_resourcelist.go` uses `tableview.Model[resourceRef]` for the
  browser table, selected resource keys, and marked-row delete targets.
- `cmd/a1s/context_sso_roles.go` uses `tableview.Model[string]` for the SSO
  account/role picker, keyed by registration/account/role identity so streamed
  merges and resorting preserve marks on the intended role. The app-specific
  `contextSSORoleFlow` owns row construction, account/role discovery, alias
  edits, credential creation, and status messages.
- `cmd/a1s/context_resource_workflow.go` uses
  `tableview.Model[config.CredentialID]` for the resource credential selector
  and `tableview.Model[string]` for the enabled-region picker. The
  app-specific `contextRegionScopeFlow` owns row construction, region discovery,
  credential/region pairing, config mutation, and status messages.
- `cmd/a1s/screen_columns.go` uses `ReplaceData` while it keeps ordering,
  required-row, and implicit-column semantics local to the column picker.

The top-level credential/scope table, SSO registration modal, delete preview,
and column-picker screens may still use `bubbles/table` directly plus local or
`selection.Model` state. Moving any remaining subflow to `tableview` should be a
small slice only if it simplifies ownership without hiding app-specific row
logic.

Tests live in `internal/tui/tableview/tableview_test.go`.
