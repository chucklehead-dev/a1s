# Columns Overlay

Code: `cmd/a1s/screen_columns.go`

`browse.ColumnPicker` (internal/app/browse) is the single-table column picker overlay. Marked rows are
visible columns; row order is display order.

## Ownership

- Builds one ordered working-copy table from schema or observed detail data.
- Adds the synthetic origin metadata columns `AccountID` and `Region` to the
  candidate rows for both single `RegionScope` and grouped browsing.
- Renders the implicit `Identifier` row as required and always marked, while
  keeping it out of persisted `resourceList.cols`.
- Lets users mark, unmark, range-mark, clear marks, and reorder rows before
  saving.
- Applies selected columns through `model.applyColumns`.
- Drops stale schema results by `(scope, type)` before repainting the table.
- Keeps table movement, marking, range-marking, clear-mark, and reorder help in
  the footer; remove, save, and cancel actions render in the header.

## Boundaries

The picker edits a working copy. `enter` saves and persists via root-model
helpers; `esc` discards by closing the overlay. It uses `bubbles/table`
directly because column rows have local ordering, mark, and required-row rules,
and uses `internal/tui/tableview.ReplaceData` for safe row/column replacement.

The visible overlay is framed through the shared modal adapter in
`cmd/a1s/modal_view.go`, which delegates border rendering to
`internal/tui/modal`. Column state and save/cancel behavior remain local to
`browse.ColumnPicker` (internal/app/browse).

Group browsing forces `AccountID` and `Region` into the live selection, even if
the working copy omits them, so grouped rows keep their origin columns. The
persisted per-type column preference remains property-only for group edits;
otherwise a grouped browsing tweak would unexpectedly make those synthetic
columns appear by default in later single-`RegionScope` views.

## Tests

Use `screen_columns_test.go` and `column_picker_property_test.go` when changing
column application, empty selected columns, schema fallback, or table shape.
