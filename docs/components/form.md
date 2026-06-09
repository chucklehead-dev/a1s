# Form Component

Package: `internal/tui/form`

`form.Model` owns a small set of named `bubbles/textinput` fields and focus
state. It is intended for short modal forms where screens still control labels,
validation, submission, and side effects.

## Responsibilities

- Build named text inputs from `FieldSpec` values.
- Focus or blur fields by name.
- Move focus forward or backward through fields with wrapping.
- Set widths for all fields.
- Report whether any field is focused.
- Read, set, and render individual field values.
- Route text input updates to the focused field.

## Caller Responsibilities

Screens own field labels, validation, status messages, submit/cancel handling,
secret display policy, persistence, and app effects. A form should never write a
config file, start an AWS command, or decide which screen opens next.

## Current Consumers

- `cmd/a1s/screen_save_export.go` uses `form.Model` for the JSONL path prompt.
- `cmd/a1s/context_forms.go` uses form models for credential/scope-table SDK,
  assumed-role, SSO, group, and rename prompts. Region-scope creation is a
  table workflow because it includes credential and region selection.

Tests live in `internal/tui/form/form_test.go`.
