# VHS demo recordings

Tapes live in `tapes/`; GIFs are written to `docs/demo/`.

## Recording

Start the demo world and record all tapes in one pass:

```
tests/vhs/record-all.sh
```

Or record a single tape:

```
tests/vhs/start-demo-world.sh
vhs tests/vhs/tapes/browse.tape
tests/vhs/stop-demo-world.sh
```

`related.tape` uses a separate world with a Redshift cluster → IAM role
secondary-key reference:

```
tests/vhs/start-related-world.sh
vhs tests/vhs/tapes/related.tape
tests/vhs/stop-related-world.sh
```

The ingest incident story tape is opt-in and self-contained while the README
hero sequence is still being built out:

```
vhs tests/vhs/tapes/ingest-readonly.tape
vhs tests/vhs/tapes/ingest-admin-repair.tape
vhs tests/vhs/tapes/ingest-s3-after.tape
```

Each tape starts `tests/vhs/start-demo-world.sh --demo-story ingest` in a
hidden setup block. `ingest-readonly.tape` records against
`a1s_demo --readonly` and writes `docs/demo/ingest-readonly.gif`.
`ingest-admin-repair.tape` records against `a1s_demo --readonly=false` and
writes `docs/demo/ingest-admin-repair.gif`. `ingest-s3-after.tape` uses
`tests/vhs/scripts/prepare-ingest-after.sh` to apply the policy fix and invoke
the processor before launching read-only, then writes
`docs/demo/ingest-s3-after.gif`.

## Tapes with hidden setup

Some tapes run a hidden shell step (a `Hide` block) before launching a1s. The
setup is worth knowing:

- **`sqs-produce.tape`** points `$HOME` at a fresh temp dir holding one source
  file (`demo-message.json`) so the shared produce-from-file picker — which
  opens at `$HOME` — shows exactly that file. The demo config/cache/AWS paths
  are absolute (env + `--config-dir`), so the `$HOME` override only steers the
  picker. The `ctrl+s` save targets `/tmp/saved-body.json` (cleared first, since
  the writer is `O_EXCL`) to avoid leaving an artifact in the repo root. This
  tape sends a message into the in-memory mock world, so it records last.
- **`metrics-custom.tape`** injects a `metrics.custom` view (`lambda-health`)
  into the generated `config.yaml` before launch, then opens it with
  `:metrics lambda-health`. The injection is idempotent (a `grep` guard), so
  re-running `record-all.sh` — which regenerates the config — re-adds it
  cleanly. The mock synthesizes `GetMetricData` series for any query, so the
  charts populate.
- **`dynamodb.tape`** points `$HOME` at a fresh temp dir holding one item file
  (`demo-order.json`) so the create-from-file picker shows a deterministic
  source. It clears `/tmp/saved-dynamo-item.json`, saves the selected item
  there with `ctrl+s`, previews `demo-order.json` via `U`, then cancels before
  confirming the write so the shared demo world remains unchanged.
- **`profile-picker.tape`** launches `a1s_demo_fresh` with tape-local
  `AWS_CONFIG_FILE` and `AWS_SHARED_CREDENTIALS_FILE` paths containing three
  deterministic static profiles. The override is scoped to that launch so the
  SDK profile picker can demonstrate discovery and batch credential creation
  without changing the shared demo world's AWS files.
- **`eks-handoff.tape`** creates tape-local fake `k9s` and `aws` binaries in a
  temp directory and prepends it to `PATH` for that launch. The fake `k9s`
  clears the terminal, prints the `KUBECONFIG` handoff path, waits briefly, and
  exits so a1s can repaint with the cleanup status.
- **`ingest-readonly.tape`** starts its own ingest story world with
  `tests/vhs/start-demo-world.sh --demo-story ingest`, then launches
  `a1s_demo --readonly`. It is not part of `record-all.sh` yet because the
  remaining admin repair and hero montage tapes still need to be recorded in
  story order.
- **`ingest-admin-repair.tape`** starts its own ingest story world, launches
  `a1s_demo --readonly=false`, edits the execution policy, invokes the Lambda
  processor, and tails the success log. It intentionally stops at the success
  log; a shorter S3-after verification tape should own the processed-object
  browser proof.
- **`ingest-s3-after.tape`** starts its own ingest story world, runs
  `tests/vhs/scripts/prepare-ingest-after.sh` to mutate that world into the
  post-repair state, then launches `a1s_demo --readonly` and shows
  `processed/order-042.json` in the S3 browser.

## Required fonts

Every tape sets:

```
Set FontFamily "JetBrains Mono,Noto Color Emoji"
```

VHS renders via headless Chromium/xterm.js. The font stack must be installed on
the recording host or the glyphs below will show as tofu boxes.

**JetBrains Mono** — the primary monospace face. Install from
https://www.jetbrains.com/lp/mono/ or your package manager
(`fonts-jetbrains-mono` on Debian/Ubuntu).

**Noto Color Emoji** — required for the three emoji a1s emits in its prompts:

| Glyph | Codepoint | Where                                                  |
|-------|-----------|--------------------------------------------------------|
| 🍖    | U+1F356   | Filter prompt (`/`) — `internal/app/browse/screen_filter.go:111`      |
| 🔎    | U+1F50E   | Detail search bar — `internal/app/browse/screen_detail_search.go:119` |
| 🥩    | U+1F969   | Resource-type picker (`:`) — `cmd/a1s/screen_resourcetype.go:235`     |

Install Noto Color Emoji from https://fonts.google.com/noto/specimen/Noto+Color+Emoji
or your package manager (`fonts-noto-color-emoji` on Debian/Ubuntu).

After installing new fonts, refresh the font cache:

```
fc-cache -fv
```

## Verifying glyph coverage before re-recording

Confirm both fonts are visible to fontconfig:

```
fc-list | grep -i "JetBrains"
fc-list | grep -i "Noto Color Emoji"
```

Both lines must produce output. If either is missing, install the font and run
`fc-cache -fv` before running `record-all.sh`.

## Validating tape syntax

```
vhs validate "tests/vhs/tapes/*.tape"
```
