# Credential Prompt Overlay

Code: `cmd/a1s/screen_credential_prompt.go`

`contexts.CredentialPromptScreen (internal/app/contexts)` is the app-owned overlay for credential challenges that
interrupt AWS-backed workflows. It prompts for MFA token codes or starts SSO
device authorization, then resumes the operation that raised the challenge.

## Ownership

- Stores the current credential challenge and retry target.
- Prompts for MFA token codes through `internal/tui/form`.
- Starts SSO authorization for expired or refresh-required SSO credentials.
- Restores the interrupted screen or overlay after submit, authorization, cancel,
  or timeout.
- Retries target activation or resource-region loading after the challenge is
  satisfied.

## Boundaries

The form component owns only local text input state. The overlay owns app
routing and retry metadata, while `contextCredentialResolver` owns challenge
submission and short-lived MFA token handling. MFA token codes and prompt
responses are not persisted.

## Tests

Use `credential_resolver_test.go` for resolver challenge behavior,
`screen_context_table_test.go` for region-loading challenges, and
`screen_resourcetype_test.go` or resume tests when target activation retries
change.
