# Configuration Guide

This guide documents CLI flags, config files, credentials, keybindings, theme,
and cache locations.

## CLI Flags

Core flags:

- `--config-dir`
- `--cache-dir`
- `--version`: print the build version and exit.
- `--reset-config`: clear the resolved config, credentials, and cache files,
  rewrite current defaults, then exit without launching the TUI.

Fetch tuning flags:

- `--page-size`
- `--prefetch-pages`: per-resource detail window.
- `--prefetch-ahead`: list rows beyond the cursor to prefetch, default `100`.
- `--detail-fetchers`
- `--rate`

`--rate` overrides `fetch.ratePerSecond` and applies to each resolved
credential+region detail-fetch bucket. `--detail-fetchers` remains the global
concurrency cap for detail workers across all buckets.

Credentials, region scopes, group scopes, theme, and keybindings are configured
in the TUI or in YAML. There are no SSO start URL, SSO region, account, role, or
region CLI flags.

## Files

Configuration is split by sensitivity.

`config.yaml` stores non-sensitive settings:

- `version`: schema marker for the v3 scope model.
- `credentials`: SDK profile, assume-role, SSO registration, and SSO role
  credential definitions. Provider values are `sdkProfile`, `assumeRole`,
  `ssoRegistration`, and `ssoRole`.
- `regionScopes`: single-region browse targets, each pointing at a
  `credentialId`.
- `groupScopes`: named collections of region scopes through `regionScopeIds`.
- `scopeAliasReservations`: the shared first-come-first-served alias namespace
  for `regionScopes` and `groupScopes`.
- `activeScope`: the persisted region/group scope plus resource type for resume.
- `resourceTypeAliases`: command-palette aliases for CloudFormation resource
  types. New and `--reset-config` configs seed common aliases here; the
  persisted map is authoritative, so edit values to override defaults or remove
  keys to delete aliases.
- `bulkWarnings`: defaults for each prefetch/export batch prompt.
- `delete`: defaults for marked-delete batches.
- `views`: per-resource-type table definitions (columns and sort).
- `fetch`, `theme`, and `keybindings`.

`credentials.yaml` stores sensitive SSO material:

- OIDC client registration and tokens under `ssoRegistrations`, keyed by the
  `ssoRegistration` credential ID.

When the file contains non-empty credentials, the payload is passphrase-encrypted
with age and wrapped in a YAML envelope. If encrypted credentials exist, startup
prompts for the passphrase before launching the TUI. Missing, empty, and
zero-value credentials files do not prompt.

The first SSO registration or authorization flow that would persist client
secrets or tokens prompts the operator to choose and confirm the credentials
passphrase in a modal that explains the passphrase protects sensitive material
such as SSO client secrets and refresh tokens. The passphrase is kept in process
memory only and is reused for later sensitive credential writes in that session.
Non-empty plaintext `credentials.yaml` files are rejected; delete the file or
run `a1s --reset-config` to start from current defaults.

Role STS credentials, MFA token codes, and credential prompt responses are never
persisted. Role credentials are resolved live when a region scope is used.

The v3 scope model is authoritative. Older v1/v2 config files fail clearly and
tell the operator to use `a1s --reset-config`. The app does not migrate old
singleton `sso`/`context` fields or v2 context-object keys into v3 scope
objects. Unrelated settings such as views, fetch, theme, and keybindings
remain normal `config.yaml` settings only when they are already in a valid v3
file.

Credential writes go through the `CredStore` seam and preserve mode `0600`.

## Locations

By default:

- Config lives under `os.UserConfigDir`.
- Caches live under `os.UserCacheDir`, normally `~/.cache/a1s`.

`--reset-config` respects `--config-dir` and `--cache-dir`. It removes the
resolved a1s config root and cache root, recreates both, writes a materialized
current-default `config.yaml`, and writes an empty `credentials.yaml` through the
credential store so the file remains mode `0600`. Cache files are not seeded;
type, scope, and prefetch cache entries regenerate lazily during normal use.

The cache directory contains:

- Global CloudFormation type descriptions from `internal/typecache`.
- Scope discovery rows from `internal/scopecache`: SSO account/role rows keyed
  by SSO registration credential, enabled regions keyed by credential,
  and the global public CloudFormation resource type list.
- Prefetch classification state from `internal/prefetchstate`.

## Resource Type Aliases

`resourceTypeAliases` maps a command-palette token to a CloudFormation resource
type. Aliases are lower-case, single-token strings and cannot shadow built-in
commands such as `credentials`, `scope`, `aliases`, `alias`, or `q!`.

New and reset configs start with these aliases:

```yaml
resourceTypeAliases:
  buckets: AWS::S3::Bucket
  db-cluster-snapshots: AWS::RDS::DBClusterSnapshot
  db-clusters: AWS::RDS::DBCluster
  db-instances: AWS::RDS::DBInstance
  db-snapshots: AWS::RDS::DBSnapshot
  ddb: AWS::DynamoDB::Table
  dynamodb: AWS::DynamoDB::Table
  ebs: AWS::EC2::Volume
  ebs-snapshots: AWS::EC2::Snapshot
  ebs-volumes: AWS::EC2::Volume
  ec2: AWS::EC2::Instance
  ec2-instances: AWS::EC2::Instance
  ecr: AWS::ECR::Repository
  ecs: AWS::ECS::Cluster
  ecs-clusters: AWS::ECS::Cluster
  ecs-services: AWS::ECS::Service
  functions: AWS::Lambda::Function
  groups: AWS::IAM::Group
  igw: AWS::EC2::InternetGateway
  instances: AWS::EC2::Instance
  key-aliases: AWS::KMS::Alias
  kms: AWS::KMS::Key
  kms-aliases: AWS::KMS::Alias
  kms-keys: AWS::KMS::Key
  lambda: AWS::Lambda::Function
  log-groups: AWS::Logs::LogGroup
  logs: AWS::Logs::LogGroup
  policies: AWS::IAM::ManagedPolicy
  queues: AWS::SQS::Queue
  rds: AWS::RDS::DBInstance
  repos: AWS::ECR::Repository
  repositories: AWS::ECR::Repository
  roles: AWS::IAM::Role
  route-tables: AWS::EC2::RouteTable
  s3: AWS::S3::Bucket
  security-groups: AWS::EC2::SecurityGroup
  sg: AWS::EC2::SecurityGroup
  snapshots: AWS::EC2::Snapshot
  sns: AWS::SNS::Topic
  sqs: AWS::SQS::Queue
  subnets: AWS::EC2::Subnet
  tables: AWS::DynamoDB::Table
  task-defs: AWS::ECS::TaskDefinition
  topics: AWS::SNS::Topic
  users: AWS::IAM::User
  volumes: AWS::EC2::Volume
  vpcs: AWS::EC2::VPC
```

The `aliases` command opens the read-only table for this map. For now, edits
are made directly in YAML or through the
`alias <alias> [<resource-type-or-alias>]` command; eventually the aliases table
can own direct editing. When the command is submitted from a resource table, the
resource type can be omitted and defaults to the table's current type.

## Views

`views` holds per-resource-type table definitions, mirroring the k9s
`views.yaml` shape with CloudFormation type names as the resource keys:

```yaml
views:
  AWS::S3::Bucket:
    columns:
      - Arn
      - tag:Team
      - Region
    sortColumn: Arn:asc
  AWS::EC2::Instance:
    columns:
      - InstanceType
      - tag:Name
```

- `columns` is the ordered display column selection saved by the column
  picker (`c`). Entries are CloudFormation property names, the synthetic
  origin metadata columns `AccountID`/`Region`, or tag columns (`tag:Key`,
  rendering the value of tag `Key` from the resource's `Tags` property).
  `Identifier` is implicit and always first; it is never persisted.
- `sortColumn` persists the table's local sort as `Column:asc` or
  `Column:desc` (the direction is the last `:`-separated segment, so a tag
  column composes as `tag:Key:desc`). Absent means arrival order. An
  unknown or unselected column is ignored rather than an error. The digit
  keys `1`-`0` write this field as the sort cycles; it is restored when the
  type's table next opens.

A type with no `views` entry uses the built-in default columns in arrival
order. The former bare `columns:` map is gone (pre-release schema break);
an old `columns:` key in `config.yaml` is ignored on load.

## Fetch Settings

`internal/config` maps config and flag values into a fetch config. Invalid or
zero config values fall back to defaults. CLI flags override config only when
the flag was explicitly set.

Preserve the zero-means-default behavior unless a change intentionally migrates
the config format.

## Batch Defaults

`bulkWarnings` seeds each prefetch/export batch:

- `dismissedDefault`: whether the prompt starts dismissed for that batch.
- `initialThreshold`: first fetched-resource count that pauses for warning.
- `thresholdMultiplier`: multiplier for repeated warning thresholds.

The prompt checkbox applies to the current batch only. It does not rewrite the
YAML default.

`delete` seeds delete batches:

- `parallelChunkSize`: maximum delete requests started in one chunk.
- `ignoreFurtherErrorsDefault`: default state of the delete-error prompt's
  ignore-further-errors checkbox.

The delete-error checkbox applies to the current delete batch only.

## Theme

Theme is configured in `config.yaml` under `theme`.

Supported color fields:

- `accent`
- `dim`
- `err`
- `crumb`

Values must be Lip Gloss ANSI16 color indexes as strings: `"0"` through `"15"`.
Unset or invalid theme fields keep the built-in defaults so golden tests remain
stable.

Theme is applied before `tea.NewProgram`.

## Keybindings

Default global keys:

- `:` command palette for built-ins, resource types, and resource-type aliases.
- `ctrl+r` refresh.
- `c` columns.
- `1`-`0` sort by the addressed visible column (3-state cycle:
  ascending, descending, cleared to arrival order).
- `E` grouped listing errors.
- `shift+p` prefetch all loaded/remaining resource pages.
- `ctrl+s` save/export.
- `+` create.
- `e` edit.
- `ctrl+d` delete.
- `enter` select.
- `esc` back.
- `?` help.
- `ctrl+c` hard-quits. It is intentionally not listed as footer help.

Help placement is split by surface. When browsing tables, stable navigation and
selection keys, `:` command palette, mark/range/clear-mark keys, and `?` help
render in the footer. Contextual actions such as refresh, columns, prefetch,
save/export, create, edit, delete, YAML, credential creation, scope creation,
rename, and SSO register/authorize render in the header.

Quitting from the command palette is the `q!` command. Plain `q` is not a
hotkey.

Credential and scope table keys:

- `credentials` command: `a` assumed role, `s` SDK credential, `r` SSO
  registration credential, `o` SSO role credential batch flow, `enter` opens
  the selected SSO registration modal, `ctrl+d` delete, `shift+r` rename alias.
- `scope` and `scopes` commands open the scope table: `r` creates region
  scopes, `g` creates a group scope, `ctrl+d` deletes, and `shift+r` renames
  aliases. `context` and `ctx` are not built-in commands.
- `aliases` opens the read-only resource-type alias table. `alias` still creates
  resource-type aliases from the command palette, and `alias <alias>` defaults
  to the current resource type when submitted from a resource table.
- Resource tables use `y` to open the selected row as YAML/detail. Resource,
  credential, scope, and picker tables still use `space`, `ctrl+space`, and
  `ctrl+\` for marking where the workflow supports marked rows.

SSO registration creation saves the credential definition, opens the
registration modal, and immediately attempts first registration and
authorization. If no credential-encryption passphrase is available yet, the app
opens an encryption modal before registration or authorization starts. SSO
registration modals persist and show the client ID plus registration and
authorization status/expirations as the device-auth flow progresses. `r`
registers or reregisters the OIDC client, and `a` authorizes the registration.
Authorization tries an existing refresh token before starting a new device-code
flow. When device authorization is needed, the authorization URL and waiting
spinner are shown inside the modal and clear after authorization succeeds. Mark
one or more SSO registration credentials in `credentials`, then press `o` to
enumerate account/role rows. Selected `ssoRole` rows can be renamed with
`shift+r` before creation.

Region scope creation mirrors the SSO role batch flow: choose or mark one or
more credentials first, then choose or mark enabled AWS regions. The region list
is the union of enabled and default-enabled regions reported by the selected
credentials. Creation writes one `regionScope` for each selected region and
supporting credential pair. Multiple created scopes also create a `groupScope`
over them.

`c`, `E`, `shift+p`, `ctrl+s`, `+`, and the `1`-`0` sort digits are list-only.
`e` and `ctrl+d` work on list and detail. Single-character hotkeys are gated behind `textEntryFocused()`
so they do not fire while typing.

`keyMap.withOverrides(cfg.Keybindings)` overlays an action-name-to-keys map onto
defaults. The rebindable action vocabulary is single-sourced as
`rebindableActions` in `keys.go`, and includes only actions whose dispatch
consults the key map through `key.Matches`.

Deliberately not rebindable:

- `up` and `down`, which are owned by bubbles components.
- `select` and `back`, which are literal enter/escape behavior.
- Credential/scope-table local keys such as `ctrl+d`, `shift+r`, `a`, `s`, `o`,
  `r`, and `g`.

Unknown actions and empty lists are ignored by application, but
`validateKeybindings` prints advisory startup warnings.

Bubble Tea v2 `Key.String()` returns the shifted character, so `shift+r` is
handled internally as `R` and can be configured as `"R"` for rebindable actions.
Context-table help renders the local rename action as `shift+r`.

## Sensitive Data Boundary

Keep sensitive data out of `Config`. SSO tokens and client secrets belong in
age-encrypted `Creds`; role STS credentials should not be persisted at all.

When adding new settings, decide whether the value is sensitive before choosing
the file. If it can authorize AWS access or contains a token or secret, it does
not belong in `config.yaml`.
