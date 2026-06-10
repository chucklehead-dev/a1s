# Credential Encryption Overlay

Code: `cmd/a1s/screen_credential_encryption.go`

`contexts.EncryptionScreen (internal/app/contexts)` is the first-use modal passphrase prompt that must
succeed before sensitive SSO credential material can be written to
`credentials.yaml`. It opens with a deferred `credentialEncryptionAction` and
runs it once the store has a passphrase.

## Ownership

- Tracks the passphrase + confirmation password fields (a `form.Model`).
- Validates non-empty + matching entries before submitting.
- Installs the passphrase via `store.Creds.SetPassphrase`, then runs the
  deferred action (`credentialEncryptionRegisterSSO` /
  `credentialEncryptionAuthorizeSSO` / both) that triggered the prompt.
- Captures `m.state`/`m.overlay` on open and restores them on close, so the
  prompt can interpose from any surface.
- Reports text-entry focus through `textEntryFocused` so global keys are
  suppressed while typing.

## Boundaries

The overlay never persists credentials itself; it only unlocks the store and
re-dispatches the deferred action. Startup decryption of an already-encrypted
`credentials.yaml` happens before model construction (see "Sensitive
Credentials" in `docs/ARCHITECTURE.md`), not through this overlay.

## Tests

`cmd/a1s/screen_credential_encryption_test.go` covers open/submit/cancel and
the deferred-action handoff.
