# Confirm Overlay

Code: `cmd/a1s/screen_confirm.go`

`mutate.ConfirmScreen` (internal/app/mutate) is the shared confirmation overlay for write operations:
delete, create, update, and bulk tag edits.

## Ownership

- Selects behavior by `confirmKind`.
- Displays delete targets, create summaries, update diffs/patches, or the tag
  batch's edit plus its affected rows (count, per-row origin scopes, and the
  "modifies N resources" danger line — see `docs/screens/tag-editor.md`).
- Dispatches confirmation to root-model submit methods.
- Lets create and update flows reopen the editor.

## Boundaries

Payloads live on the root model or create/edit sessions. The confirm overlay is
display and dispatch only; it does not validate schemas, compute patches, start
waiters, or own editor temp files.

Create and update failures open the shared error modal with operation, type,
scope, identifier when known, and the formatted SDK error reason. Create/update
validation or submit errors that can be corrected in the editor remain annotated
in the draft file and reopen the editor instead of interrupting that workflow
with a modal. Delete and bulk tag failures never reach the modal from here:
every confirmed delete or tag batch — single-row or marked — runs on the
shared row-batch machinery, whose delete-error prompt owns failure handling.

## Tests

Use `screen_confirm_test.go`, create/edit tests, and delete batch tests when
changing confirmation text or submit/cancel behavior.
