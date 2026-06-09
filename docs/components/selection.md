# Selection Component

Package: `internal/tui/selection`

`selection.Model[K]` owns marked-row state for any ordered key set. It is pure
state: callers supply row keys, selectable predicates, rendering, and side
effects.

## Responsibilities

- Track a mark set keyed by comparable row keys.
- Toggle the row at the current cursor.
- Mark a range from the nearest marked row to the current cursor.
- Return marks in current row order.
- Copy mark maps on input and output so callers cannot mutate internal state by
  accident.

## Caller Responsibilities

Callers own the ordered key slice and decide which rows are selectable. They
also own cursor movement, table rendering, delete/edit/create behavior, and help
text. A selectable predicate should reject header, group, or synthetic rows when
those rows should not become action targets.

## Current Consumers

- `internal/tui/tableview` embeds `selection.Model` for keyed table marks.
- `cmd/a1s/screen_context_table.go` uses it directly for SSO registration
  credential marks, region-scope marks, and SSO account/role marking.

## Invariants

- Out-of-range cursors do not change marks.
- `MarkRange` behaves like `Toggle` when no anchor mark exists.
- Nearest-mark ties choose the lower row index to preserve existing range-mark
  behavior.
- `Ordered` returns only marked keys that still exist in the current key slice.

Tests live in `internal/tui/selection/selection_test.go`.
