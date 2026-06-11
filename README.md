# a1s

> Note: this codebase is AI-generated, under active development and testing, and
> should be used at your own peril.

`a1s` is a terminal UI for browsing AWS resources through the CloudControl API.
It is organized around credentials, scopes, and resource types:

- Credentials define how AWS access is obtained: A1s supports SDK profiles, assumed roles (with role chaining), and self-managed IAM Identity Center SSO registrations and roles.
- Scopes define where to browse: one credential in one region, or a named group
  of region scopes.
- Resource type aliases let short commands such as `s3`, `ec2`, or `roles`
  resolve to CloudFormation resource type names.

The interface is intentionally close to k9s: browse tables, mark rows, sort
and filter resource rows, view and edit resource details as YAML, jump
between related resources, tail CloudWatch logs and CloudTrail history,
prefetch details for selected columns, and export filtered or full resource
data.

## Install

Download a release archive from GitHub Releases and put the `a1s` binary on your
`PATH`.

Supported release targets:

- Linux amd64 and arm64
- macOS arm64
- Windows amd64 and arm64

You can also build from source:

```bash
go build -o ./a1s ./cmd/a1s
```

## Requirements

`a1s` uses the AWS SDK for Go and the credentials available to that SDK. SDK
profile credentials can come from the normal AWS config files, environment
variables, SSO cache, instance metadata, or any other SDK-supported provider.

The AWS principal you browse with needs permissions for the AWS services and
CloudControl calls used by the selected resource type. Some resource types are
region-specific and some are global; CloudControl availability varies by type
and region.

## First Run

Start the TUI:

```bash
a1s
```

If no credentials or scopes exist, the app opens the credentials table.

Create a credential:

- Press `s` for an SDK profile credential.
- Press `a` for an assume-role credential.
- Press `r` for an SSO registration.
- Mark one or more SSO registrations and press `o` to create SSO role
  credentials.

Create a scope:

- Open the command palette with `:`.
- Run `scope` or `scopes`.
- Press `r` to create region scopes from one or more credentials.
- Press `g` to group marked region scopes.

![Creating an SDK credential and region scopes](docs/demo/scopes.gif)

Browse resources:

- Open the command palette with `:`.
- Enter a resource type such as `AWS::S3::Bucket`, or use an alias such as `s3`.
- Use arrows or `h`/`j`/`k`/`l` to move through rows.
- Press `y` to open the selected resource as YAML; `/` inside the detail view
  searches the YAML (`n`/`N` jump between matches).
- Press `Y` to copy the selected row's identifier to the clipboard.
- Press `/` to filter the active resource table. Filters have modes: plain
  text is a case-insensitive substring, `re:` is a regex, `~` is a fuzzy
  subsequence match, and a leading `!` inverts any of them.
- Press digits `1`–`9` (and `0` for the 10th column) to sort by the addressed
  visible column; repeat to cycle ascending → descending → off. The sort
  persists per resource type.
- Press `c` to choose columns, including `tag:Key` tag columns.
- Press `shift+p` to prefetch resource details.
- Press `ctrl+s` to save or export.
- Recall earlier palette commands and filter queries with up/down — both
  prompts keep a per-session history.
- Press `?` to open the fullscreen help screen (grouped by General, Resource
  Table, and service-specific sections).
- Run `q!` from the command palette to quit.

![Row marks, live filtering, the column picker, and YAML detail](docs/demo/browse.gif)

![Fullscreen help screen](docs/demo/help.gif)

Press `o` to open the selected resource's related references; `enter` on a
jumpable row peeks the referenced resource read-only, and peeks chain.

![Related references modal and read-only peek](docs/demo/related.gif)

Press `l` on a log-capable resource (log groups, Lambda functions) to tail
its CloudWatch logs — `f` follows live; press `H` on any resource for its
CloudTrail event history. `[`/`]` widen and narrow the time window.

![CloudWatch Logs and CloudTrail history panes](docs/demo/streams.gif)

While a scope is active, a1s watches its CloudTrail event history in the
background and raises a `● N changes` badge when something in the scope
changes; run `:changes` to open the scope-wide change feed. Rows that were
touched by a recent change event are marked with a `·` staleness dot in the
table until they are refreshed.

## Lambda Invoke

Press `i` on an `AWS::Lambda::Function` row to invoke the function. a1s opens
the payload in `$EDITOR` as a JSON file (defaulting to `{}`); save and quit to
advance to the confirmation modal, which shows the function name, payload
size, and invocation type (`RequestResponse` or `Event`, toggled with `t`).
Press `y` to invoke. The result view shows the HTTP status, any function error,
the response payload, and the CloudWatch log tail. Press `l` from the result
view to jump directly to the function's CloudWatch logs.

![Lambda payload editor, confirmation, and result view](docs/demo/invoke.gif)

## CloudWatch Metrics

Press `M` on any row whose resource type has catalogued metrics to open a 2×2
sparkline grid for that resource. The grid shows up to four preset metrics
(Invocations/Errors/Duration/Throttles for Lambda, CPU/network for EC2, and so
on) loaded in one batched call. Use `[` to widen the time window (1h → 3h →
24h → 7d), `]` to narrow it, and `r` to refresh. Press `esc` to close.

![2×2 metrics sparklines for a Lambda function](docs/demo/metrics.gif)

## SSM Sessions

Press `!` on an `AWS::EC2::Instance` row to start an SSM Session Manager
session for that instance. a1s verifies that the instance is SSM-managed, then
lets you choose between an interactive shell or a port-forwarding session. A
port-forwarding session prompts for local and remote ports. Press `y` on the
confirmation modal to start the session; a1s calls `ssm:StartSession` and
hands the terminal over to the `session-manager-plugin` binary for the duration
of the session.

SSM sessions require the `session-manager-plugin` binary on `PATH`. Install it
from the [AWS documentation](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html).
SSM sessions are blocked in read-only mode.

## Views

Per-type table layout lives in a k9s-style `views:` section of `config.yaml`:
an ordered `columns` list (property names, `AccountID`/`Region` origin
columns, or `tag:Key` entries) plus a persisted `sortColumn: Name:asc`.
Column-picker and digit-sort changes write back to the active type's view.

Press `T` over marked rows to bulk-set or remove a tag, then use `c` → `t` in
the column picker to add a `tag:Key` column that shows the tag values inline.

![Bulk tag edit and the tag:Team column](docs/demo/tags.gif)

## Read-Only Mode

Start with `a1s --readonly` (or set `readOnly: true` in `config.yaml`) to
disable resource create, edit, and delete for the session. The header shows
an `[RO]` marker; `--readonly=false` lifts a read-only config for one run.

## Theming

`skin: <name>` in `config.yaml` selects a color skin, k9s-style: built-ins
plus user skins from a `themes/` directory next to the config file. A
`theme:` block overrides individual roles on top of the skin. Credentials
and scopes accept an `accent:` color used while that scope is active — a
visual guard rail for production accounts.

![Live skin switch via the command palette](docs/demo/theme.gif)

## Resource Type Aliases

New configs include common aliases for resource types such as S3 buckets, EC2
instances, EBS volumes and snapshots, RDS instances, IAM roles and policies,
Lambda functions, SQS queues, SNS topics, and VPC resources.

Use the command palette to add an alias:

```text
alias buckets AWS::S3::Bucket
```

Use `aliases` to open the read-only alias table. Aliases are also stored in
`config.yaml` under `resourceTypeAliases`, where they can be edited directly.

## SSO Credentials

In addition to typical SDK-managed credentials, A1s can also make IAM Identity
Center SSO registrations directly. SSO registrations are treated as a type of
credential. Creating one opens a registration modal and starts OIDC client
registration and device authorization. The modal shows the client ID,
registration expiration, authorization status, and authorization expiration.

The first SSO flow that writes sensitive material prompts for a passphrase. That
passphrase encrypts SSO client secrets and refresh tokens with
[`age`](https://github.com/FiloSottile/age) before they are written to
`credentials.yaml`. If encrypted credentials already exist, startup prompts for
the passphrase before launching the TUI.

![SSO device authorization and role credential creation](docs/demo/sso.gif)

## Writing Resources

`+` opens a schema-derived YAML skeleton in `$EDITOR`; fill in the required
fields, save, and confirm to send the create through CloudControl. Status polls
until the operation reaches SUCCESS and the new row appears in the list.

![Creating a resource from a schema skeleton](docs/demo/mutate.gif)

`e` opens the selected resource's live YAML in `$EDITOR`. After saving, a1s
shows a diff and asks for confirmation before patching via CloudControl. Press
`esc` to cancel without writing.

![Editing a resource and cancelling the diff](docs/demo/edit-cancel.gif)

## Configuration

Configuration is split by sensitivity:

- `config.yaml` stores non-sensitive settings, credentials definitions, scopes,
  aliases, views (columns and sort), fetch settings, keybindings, read-only
  mode, and skin/theme values.
- `credentials.yaml` stores sensitive SSO registration material and is encrypted
  when it contains non-empty credentials.

By default these files live under the platform user config directory in an `a1s`
subdirectory. On Linux this is usually `~/.config/a1s`.

Caches live under the platform user cache directory in an `a1s` subdirectory. On
Linux this is usually `~/.cache/a1s`.

Useful flags:

```bash
a1s --config-dir ./config --cache-dir ./cache
a1s --reset-config
a1s --version
```

`--reset-config` clears the resolved config, credentials, and cache locations,
then writes current minimal defaults without launching the TUI.

See [`docs/CONFIGURATION.md`](docs/CONFIGURATION.md) for the full config,
keybinding, theme, and cache reference.

## Development

Common verification commands:

```bash
gofmt -l ./cmd/a1s ./internal
go vet ./...
go test ./...
npm run test:bombadil:types
```

See [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md) and
[`docs/TESTING.md`](docs/TESTING.md) for maintainer workflows, architecture
notes, golden tests, Bombadil terminal tests, and live AWS smoke testing.

## License

`a1s` is licensed under the Apache License 2.0. See
[`LICENSE`](LICENSE).
