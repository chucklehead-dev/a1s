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

The interface is intentionally close to k9s: browse tables, mark rows, view and edit resource
details as YAML, filter resource rows, prefetch details for selected columns,
and export filtered or full resource data.

## Demo

Browsing: row marks, live filtering, the column picker, and YAML detail.

![Browsing resources](docs/demo/browse.gif)

First run: create an SDK credential, region scopes (grouped automatically),
and land in the browser.

![Credentials and scopes](docs/demo/scopes.gif)

Writes go through CloudControl: `+` opens a schema-derived skeleton in
`$EDITOR`, the create is confirmed, and the status polls to success.

![Creating a resource](docs/demo/mutate.gif)

The recordings run against a deterministic local mock world
(`tests/vhs/record-all.sh`); more flows — SSO device authorization and the
edit/diff loop — are in [`docs/demo/`](docs/demo/).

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

Browse resources:

- Open the command palette with `:`.
- Enter a resource type such as `AWS::S3::Bucket`, or use an alias such as `s3`.
- Use arrows or `h`/`j`/`k`/`l` to move through rows.
- Press `y` to open the selected resource as YAML.
- Press `/` to filter the active resource table.
- Press `c` to choose columns.
- Press `shift+p` to prefetch resource details.
- Press `ctrl+s` to save or export.
- Run `q!` from the command palette to quit.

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

## Configuration

Configuration is split by sensitivity:

- `config.yaml` stores non-sensitive settings, credentials definitions, scopes,
  aliases, columns, fetch settings, keybindings, and theme values.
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
