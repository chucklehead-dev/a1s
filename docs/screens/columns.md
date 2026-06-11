# Columns Overlay

Code: `internal/app/browse/screen_columns.go` (adapter in
`cmd/a1s/browse_adapters.go`)

`browse.ColumnPicker` (internal/app/browse) is the single-table column picker.
It renders as a CENTERED MODAL over the resource list
(`overlayRenderCenteredModal` in `cmd/a1s/registry.go`): the list and its
body-border title stay visible behind the framed picker, like the
save/export modal. Marked rows are visible columns; row order is display
order.

## Ownership

- Builds one ordered working-copy table from schema or observed detail data.
- Adds the synthetic origin metadata columns `AccountID` and `Region` to the
  candidate rows for both single `RegionScope` and grouped browsing.
- Renders the implicit `Identifier` row as required and always marked, while
  keeping it out of persisted `resourceList.cols`.
- Lets users mark, unmark, range-mark, clear marks, and reorder rows before
  saving.
- Opens a one-field tag-key form (`internal/tui/form`) on `t`: `enter` adds
  the `tag:Key` column to the working copy selected (cursor parked on it, no
  duplicate rows), `esc` cancels. While the form is focused the overlay
  registry reports text entry (`ColumnPicker.TextEntryFocused`), so typed
  characters never fire global single-char hotkeys. The tag column persists
  through the picker's normal enter-save.
- Applies selected columns through `model.applyColumns`.
- Drops stale schema results by `(scope, type)` before repainting the table.
- Keeps table movement, marking, range-marking, clear-mark, and reorder help in
  the footer; remove, tag-column, save, and cancel actions render in the
  header.

## Boundaries

The picker edits a working copy. `enter` saves and persists via root-model
helpers; `esc` discards by closing the overlay. It uses `bubbles/table`
directly because column rows have local ordering, mark, and required-row rules,
and uses `internal/tui/tableview.ReplaceData` for safe row/column replacement.

The visible overlay is framed through the shared modal adapter in
`cmd/a1s/modal_view.go`, which delegates border rendering to
`internal/tui/modal`: the picker view's first line (`Columns`, or
`Tag Column` while the tag form is open) becomes the modal frame title via
`tuimodal.TitleAndBody`, and the table is sized to the modal's content width
with its height capped to fit the body (`ColumnPicker.tableHeight`). Column
state and save/cancel behavior remain local to `browse.ColumnPicker`
(internal/app/browse).

Group browsing forces `AccountID` and `Region` into the live selection, even if
the working copy omits them, so grouped rows keep their origin columns. The
persisted per-type column preference remains property-only for group edits;
otherwise a grouped browsing tweak would unexpectedly make those synthetic
columns appear by default in later single-`RegionScope` views.

## Tests

Use `screen_columns_test.go` and `column_picker_property_test.go` when changing
column application, empty selected columns, schema fallback, or table shape.
The tag form is covered by `internal/app/browse/tag_columns_test.go` (add,
cancel, dedupe), `cmd/a1s/tag_columns_test.go` (key dispatch, hotkey
suppression, persistence), and the `columns/tag_form` golden.
