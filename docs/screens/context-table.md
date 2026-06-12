# Credential And Scope Tables

Code:

- `cmd/a1s/screen_context_table.go`
- `cmd/a1s/context_table_chrome.go`
- `cmd/a1s/context_forms.go`
- `cmd/a1s/context_assume_role_prompt.go`
- `cmd/a1s/context_sdk_prompt.go`
- `cmd/a1s/context_sso_prompt.go`
- `cmd/a1s/context_rename_prompt.go`
- `cmd/a1s/context_group_prompt.go`
- `cmd/a1s/context_workflows.go`
- `cmd/a1s/context_sso_registration.go`
- `cmd/a1s/context_sso_roles.go`
- `cmd/a1s/context_resource_workflow.go`
- `cmd/a1s/context_delete_workflow.go`
- `cmd/a1s/context_delete_plan.go`
- `cmd/a1s/context_table_rows.go`
- `cmd/a1s/context_mutation.go`
- `cmd/a1s/load_progress.go`
- `cmd/a1s/table_selection.go`

`contexts.TableScreen (internal/app/contexts)` manages credentials, region scopes, group scopes, and the
read-only resource-type alias table. SSO registration and SSO role records are
credential providers in the credentials table. It is still the largest TUI
surface after the initial component extraction.

## Ownership

- Shows credential, scope, and alias tables.
- The alias table is read-only and renders persisted `resourceTypeAliases`,
  including the common aliases seeded into new/reset config files.
- Creates SDK, assumed-role, SSO registration, and SSO role credentials.
- Creates SDK credentials through a profile picker: `s` discovers the shared
  config/credentials files' profiles (section-header scan in
  `internal/awsclient/sdkprofiles.go` — the Go SDK has no ListProfiles API),
  enriched best-effort with a credential-source kind and region. Marked rows
  become `sdkProfile` credentials with the profile name as the default alias;
  profiles that already back a credential render as `exists` and are not
  re-creatable. `m` falls through to the original manual two-field form, whose
  esc returns to the picker.
- Creates region scopes and group scopes.
- Opens an SSO registration modal from the selected credential row. The modal
  shows client ID, registration and authorization status/expirations, Register
  or Reregister, Authorize, and the inline authorization URL plus waiting
  spinner. Creating an SSO registration opens this modal and immediately
  attempts first registration and authorization. If no credentials passphrase is
  available yet, registration or authorization first opens the credential
  encryption modal explaining that the passphrase protects sensitive material
  such as client secrets and refresh tokens, then resumes the SSO action after
  the passphrase is confirmed. Registration and token material are persisted as
  the modal progresses so the visible Client ID and expirations reflect durable
  credential state.
- Creates SSO role credentials by marking one or more SSO registration
  credentials, enumerating account/role rows for each selected registration, and
  creating selected role credentials. Cached account/role rows may render while
  fresh discovery runs; fresh discovery starts account-role requests as account
  pages arrive, merges completed account-role batches into the table, and shows
  registration/account completion plus row counts in the breadcrumb row.
  Successful refresh replaces rows for the refreshed registration by
  registration/account/role key so cached and fresh rows do not duplicate.
  Pending account/role aliases can be renamed before the marked rows are
  created.
- Creates region scopes by selecting or marking one or more credentials, then
  selecting or marking enabled AWS regions. The region table is the union of
  enabled/default-enabled regions reported by the selected credentials. Region
  discovery fans out across selected credentials, merges each credential result
  as it arrives, and shows completed/pending credential progress plus region
  counts in the breadcrumb row. Creation writes one `regionScope` for each
  selected region and supporting credential pair; multiple created scopes also
  create a `groupScope`.
- Renames credentials and scopes and applies alias validation.
- Deletes credential and scope configuration through
  `ctrl+d`, including SSO registration cascades to SSO role credentials,
  assumed-role children, region scopes, groups, sensitive SSO registration
  creds, and scope-discovery cache entries.
- Activates a selected region or group scope. If a resource type is active or
  remembered in `activeScope.resourceType`, it switches straight to the resource
  list for that type; if no type is available, it hands off to the focused
  resource-type picker for the selected scope.
- Starts or refreshes SSO authorization inside the registration modal. If a
  refresh token is present, authorization first attempts a refresh before
  starting a new device-code flow.
- Marks SSO registration credentials, region scopes, SSO account/role rows,
  resource credential rows, and region picker rows through shared selection
  helpers. The SSO account/role picker stores marks by
  registration/account/role key, the resource credential selector stores marks
  by credential ID, and the region picker stores marks by region name so
  streamed row merges and resorting do not move marks to a different row.
- Splits table help placement: movement, selection/back, command palette, and
  marking keys stay in the footer for normal tables, while credential/scope
  creation, delete, rename, SSO register/authorize, and SSO role alias actions
  render in the header.

## Split Files

- `screen_context_table.go`: screen state, the base table's key routing
  (`updateTableMode`), table rendering, marks, activation, and the workflow
  mode enum.
- `context_modes.go`: `contextModeRegistry` — the single registration point
  for the modal sub-modes. Each entry declares the mode's update handler,
  prompt body, mode-specific sizing, help bindings/layout, text-entry focus,
  and loading status; the screen's dispatch methods are registry lookups, with
  table mode (deliberately unregistered) keeping the default arms. Adding a
  mode means one enum value before `contextTableModeEnd` plus one entry here
  (`TestEveryContextModeIsRegistered` enforces both).
- `context_table_chrome.go`: title/empty text, the base table's help placement
  and footer bindings, and table column sizing.
- `context_forms.go`: form field constants, shared prompt form construction,
  shared form prompt update/view helpers, and text-entry focus checks.
- `context_assume_role_prompt.go`: assume-role credential prompt spec,
  open/update routing, source defaulting, and submission side effects.
- `context_sdk_prompt.go`: SDK credential prompt spec, open/update routing, and
  submission side effects.
- `context_sso_prompt.go`: SSO registration prompt spec, open/update routing,
  start URL validation, credential creation, and handoff to registration and
  authorization.
- `context_rename_prompt.go`: credential and scope rename prompt routing,
  modal view, alias validation, config mutation, and table refresh.
- `context_group_prompt.go`: group scope prompt routing, selected or marked
  region-scope selection, modal view, validation, config mutation, and table
  refresh.
- `context_workflows.go`: runtime refresh after config mutation.
- `context_sso_registration.go`: SSO registration modal update/view logic,
  device authorization, credential material persistence, and
  registration/token expiry formatting.
- `context_sso_roles.go`: SSO registration selection plus
  `contextSSORoleFlow`, which owns account/role discovery, cached/fresh row
  merging, pending alias rename, marking, and SSO role credential creation.
- `context_resource_workflow.go`: `contextRegionScopeFlow`, which owns
  credential selection, enabled-region loading, region marking, and region/group
  scope creation after region selection.
- `context_delete_workflow.go`: delete preview, confirmation, submission side
  effects, cache invalidation, and active-target cleanup.
- `context_delete_plan.go`: delete cascade planning, dependent config/creds
  rewrites, preview line ordering, and alias/group filtering.
- `context_table_rows.go`: row construction for credential, scope, and alias
  tables.
- `context_mutation.go`: app-level config mutation and parsing adapters.
- `load_progress.go`: app-local pending/completed progress counters shared by
  context-table async loaders.
- `table_selection.go`: app-local marked-row-or-cursor fallback selection
  helper shared by table workflows.

The SSO account/role picker is grouped under `contextSSORoleFlow`, which uses
`internal/tui/tableview.Model` keyed by registration/account/role identity so
streamed row merges and resorting preserve marks on the intended role. Region
scope creation is grouped under `contextRegionScopeFlow`, which uses keyed
`tableview.Model` instances for both stages: credential rows are keyed by
credential ID and enabled-region rows are keyed by region name. These table
models own cursor, viewport, and mark state. The flows own row construction,
loader progress, AWS discovery commands, status text, config mutation, and the
convention that marked rows define action scope when present, otherwise the
cursor row is used. `contexts.TableScreen (internal/app/contexts)` keeps the workflow mode, sizing, and
top-level table ownership.

## Boundaries

Most text prompts use `internal/tui/form`, but region-scope creation is a
table workflow because region discovery is loaded from AWS and supports marked
multi-select. The context table owns labels, validation messages, config
mutation, device-auth transitions, delete cascade policy, and status text.
Reusable form components must not write config, start AWS commands, or route
screens.

Prompt and picker subflows are framed through the shared modal adapter in
`cmd/a1s/modal_view.go`, which delegates border rendering to
`internal/tui/modal`. The modal layer is visual only; the context table still
owns workflow mode, focused form fields, validation, and mutations.

## Tests

Use `screen_context_table_test.go`, config/scope tests, and command grammar
tests when changing credential/scope rows, aliases, mutations, or device-auth
returns.
