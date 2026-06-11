# Delete Error Overlay

Code: `cmd/a1s/screen_delete_error.go`

`mutate.DeleteErrorScreen` (internal/app/mutate) handles the first failure in a
row batch — a marked or single-row delete, or a bulk tag update (the shared
machinery; the title reads "Tag update failed" from the batch's op). It lets
the user abort, retry, continue, or ignore further errors in the current batch.

## Ownership

- Displays the failed target and last error from `model.deleteBatch`.
- Stores the batch-scoped ignore-further-errors checkbox.
- Resolves the failure through `model.resolveDeleteBatchFailure`.

## Boundaries

The ignore flag is batch scoped. It is seeded from configuration when opened,
but toggling it here must not persist a new default.

## Tests

Use delete batch tests and confirm-screen tests when changing failure recovery
or ignore-further-errors behavior.
