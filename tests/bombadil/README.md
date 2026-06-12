# Bombadil Specs

This directory contains TypeScript Bombadil terminal specifications for `a1s`.
The project guidance and upstream manual live under `docs/testing/bombadil/`.

## Files

- `a1s-readonly.ts`: read-only terminal spec for hermetic or fake-provider runs.
- `a1s-sdk-mock.ts`: hermetic SDK-mock swarm spec backed by generated
  CloudFormation schemas, resources, and AWS call-log verification.
- `a1s-live-readonly.ts`: live AWS read-only spec. It assumes valid SDK or
  assume-role credentials and must run only against copied config/credential
  files.
- `lib/extractors.ts`: row-based terminal state extraction.
- `lib/actions.ts`: state-aware generated terminal actions.
- `lib/properties.ts`: shared read-only and live-safety properties.
- `types/bombadil-terminal.d.ts`: local type shim for the experimental terminal
  API.

## Current Bombadil Constraint

Terminal specs require a source-built `bombadil` binary with
`terminal test --specification` support — that interface is unreleased and
exists only on upstream `main`, so no tagged release asset works (v0.5.0's
`terminal test` has no `--specification`). The npm package is still useful for
TypeScript definitions, but `npm run` puts `node_modules/.bin` before the normal
`PATH`, so the wrapper scripts deliberately skip `node_modules/.bin/bombadil`.
Set `BOMBADIL_BIN=/absolute/path/to/bombadil` if the resolver finds the wrong
binary.

There is also an **upper bound**: the binary must be built from a commit at or
before bombadil `#188` (`410f091f`, 2026-06-05). Bombadil `#190` (2026-06-10)
reworked the terminal `State` from `rows: string[]` into a styled cell grid,
which the `@antithesishq/bombadil@0.5.0` npm runtime these specs import cannot
process (it fails with `cannot convert 'null' or 'undefined' to object`). The CI
lanes pin that rev via `BOMBADIL_REV`. To move past `#190`, bump the npm package
and update `types/bombadil-terminal.d.ts` + `lib/extractors.ts` to the new model
together.

The wrappers build `a1s` first and pass Bombadil an absolute executable path.
Manual testing showed that `go run ./cmd/a1s` and relative executable paths can
be interpreted from an unexpected working directory under Bombadil's terminal
driver.

## Hermetic Run Shape

The hermetic spec should run against a deterministic `a1s` test command or
wrapper that starts with fake v3 scopes, resource types, resources, schemas,
and details:

```bash
npm run test:bombadil:readonly
```

By default this builds `.tmp/bombadil-bin/a1s` and writes a fresh trace directory
under `.tmp/bombadil-readonly.*`. To run a prebuilt executable instead, set
`A1S_BOMBADIL_EXE=/absolute/path/to/a1s`.

## SDK Mock Run Shape

Use the SDK mock wrapper when the run should exercise real AWS SDK clients
without live AWS:

```bash
npm run test:bombadil:sdk-mock
```

Set `A1S_BOMBADIL_SWARM_PROFILE` to choose a deterministic action/data profile,
for example `list-basic`, `detail-heavy`, `columns-schema`, `group-errors`,
`prompt-aliases`, `resize-overlay`, or `export-prefetch`. Set
`A1S_BOMBADIL_SWARM_SEED` to reproduce a generated scenario.

The wrapper writes `scenario.json`, `oracle.json`, generated config files,
`aws-mock-calls.jsonl`, `aws-mock-call-report.json`, and Bombadil traces under
`.tmp/bombadil-sdk-mock.*` unless `BOMBADIL_OUTPUT_PATH` is set.

Run every SDK mock profile with:

```bash
npm run test:bombadil:sdk-mock:profiles
```

The profile runner writes one output directory per profile/seed plus
`summary.tsv` under `.tmp/bombadil-sdk-mock-profiles.*`. Override
`A1S_BOMBADIL_SWARM_PROFILES` or `A1S_BOMBADIL_SWARM_SEEDS` with space- or
comma-separated values to narrow or expand the matrix. Set
`A1S_BOMBADIL_SWARM_FAIL_FAST=1` to stop after the first failure.

## Live AWS Run Shape

The live spec is opt-in and read-only. It must not run against the user's real
config directory directly; copy `config.yaml` and `credentials.yaml` into a temp
directory first.

Recommended command shape:

```bash
A1S_BOMBADIL_LIVE=1 \
A1S_LIVE_CONFIG_DIR=/path/to/a1s/config \
npm run test:bombadil:live
```

The live action generator never emits `q`, Ctrl-C, or `y`. Confirm overlays are
cancelled with `n` or `esc`, so delete requests are not submitted. Credential
and scope creation, alias rename, and submit paths are not generated in live
read-only runs.

Create and edit cancel flows are covered by the hermetic generator. The live
wrapper forces a no-op `EDITOR` and `VISUAL` defensively, but the live generator
still must not emit `+` or `e`; external editor frames are live-safety
violations.

## Diagnosing Violations

Use `docs/testing/bombadil/README.md` as the runbook for trace triage. In
short: find the `violations` line in `trace.jsonl`, inspect the preceding action
timeline, then decide whether the failure is an app rendering bug, an extractor
classification bug, or a real property violation.

Common extractor pitfalls:

- A header overlay badge is not enough to prove the visible body changed.
- `loading…`, status text, and footer help are not resource identifiers.
- Live safety failures involving `q!`, Ctrl-C, `y`, device authorization,
  credential/scope creation, alias rename, external editor frames, or mutation
  progress should be treated as generator or wrapper defects first.

## GitHub Actions

The **Live Bombadil** workflow in the PRIVATE companion repo
(`chucklehead-dev/a1s-ci` — relocated so logs with account IDs stay private;
see `ci-private/README.md`) runs the live read-only spec manually via
`workflow_dispatch`, checking this repo out at a target ref. It configures AWS
credentials through GitHub OIDC, writes a temporary v3 config using one SDK
credential plus four assume-role credentials, installs Bombadil through Nix,
and uploads Bombadil traces. The workflow assumes the fixture roles/resources
from `terraform/live-bombadil-fixtures/` already exist; OpenTofu is applied
separately, not by the Bombadil workflow. The hermetic sdk-mock swarm lane
(`.github/workflows/bombadil-swarm.yml`) stays in this repo.
