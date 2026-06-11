# Tag Editor Overlay

Code: `cmd/a1s/screen_tag_editor.go` (adapter), `internal/app/mutate/screen_tag_editor.go`,
`internal/app/mutate/flow_tags.go`, `internal/app/mutate/tag_patch.go`

`mutate.TagEditorScreen` is the bulk tag editor's stage-one modal form, opened
with `T` from the resource list over the marked rows (else the selected row).
It collects one tag edit — an operation selector (`set value` | `remove`), a
tag key, and a value hidden for remove — then hands off to the shared confirm
overlay (`mutate.ConfirmTags`), which lists every affected row with its origin
scope and the danger line "modifies N resources". A confirmed batch runs on
the shared row-batch machinery (the delete batch's engine, `BatchOp`
discriminated): one CloudControl `UpdateResource` RFC 6902 patch per row,
routed through the row's origin scope.

## Ownership

- Uses `form.Model` for the key/value inputs; `tab`/`shift+tab` cycle key →
  value → operation selector (value skipped for remove), `space`/`←`/`→`
  toggle the operation while its row is focused.
- `enter` validates (key required, warned in status) and arms the confirming
  tag batch via `BeginTagConfirmation`; `esc` cancels stage one without arming
  anything. `esc`/`n` on the confirm cancels the whole flow
  (`CancelTagConfirmation`).
- Targets are resolved at open time (`SelectedTagTargets`): marked rows in row
  order, else the cursor row; list surface only.
- Patch construction (`BuildTagPatch`) runs per target against the row's FRESH
  current state, fetched through the origin scope's priority getter at launch
  (list rows are sparse and often omit Tags). Both CloudFormation Tags shapes
  are patched shape-preservingly: the `[{Key,Value}]` list (replace the
  matching element's value in place, or append a canonical element; removes
  descend so indices stay valid) and the plain map. A resource without a Tags
  property gains one in the canonical list shape on set. A row already
  satisfying the edit yields an empty patch and completes WITHOUT an update
  call, so re-running a batch is idempotent.
- Batch progress, per-row failures (abort/retry/continue + ignore-further-
  errors), chunking, and stale-result guards are the shared delete-batch
  machinery; the pause overlay's title reads "Tag update failed" from the
  batch op. Completion invalidates each updated row's cached detail and
  reloads the list, so selected `tag:Key` columns repaint the new values.

## Boundaries

Read-only mode gates entry at the dispatch level in `handleMutationEntryKeys`
(`readOnlyGate`), never inside the flow, so cancel paths stay untouched. The
chunk size and ignore-further-errors seed come from the `delete` config
section — they shape batch pacing and error policy, not delete semantics.
While a text input is focused the overlay registry's text-entry gate
suppresses global single-character hotkeys.

## Tests

`internal/app/mutate`: `flow_tags_test.go` (fakeHost flow + per-origin
routing), `tag_patch_test.go` (both shapes, add-to-absent, remove-last-tag),
`tag_patch_property_test.go` (hegel: shape-preserving + idempotent against
the testworld applicator). `cmd/a1s`: `screen_tag_editor_test.go` (dispatch,
gates, cancel paths), goldens `testdata/overlay/tag_editor.golden` and
`testdata/overlay/confirm_tags.golden`, and the integration round trip
`TestIntegration_BulkTagEditorPatchesAndShowsTagColumn` in
`vt_mock_surfaces_test.go`.
