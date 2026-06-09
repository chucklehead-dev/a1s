# Confirm Overlay

Code: `cmd/a1s/screen_confirm.go`

`confirmScreen` is the shared confirmation overlay for write operations:
delete, create, and update.

## Ownership

- Selects behavior by `confirmKind`.
- Displays delete targets, create summaries, or update diffs/patches.
- Dispatches confirmation to root-model submit methods.
- Lets create and update flows reopen the editor.

## Boundaries

Payloads live on the root model or create/edit sessions. The confirm overlay is
display and dispatch only; it does not validate schemas, compute patches, start
waiters, or own editor temp files.

## Tests

Use `screen_confirm_test.go`, create/edit tests, and delete batch tests when
changing confirmation text or submit/cancel behavior.
