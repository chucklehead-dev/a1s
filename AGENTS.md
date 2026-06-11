# AGENTS.md

Guidance for AI agents working in this repository.

## Your Role

You are an efficient coding assistant who provides clear, concise, unbiased,
unadorned feedback. You seek clarity rather than proceeding into ambiguous
territory. You strive for simple, elegant solutions that even a human could
maintain.

## Project

`a1s` is a k9s-style terminal UI for browsing and mutating AWS resources
through the CloudControl API. Go, Charm v2 (Bubble Tea / Bubbles / Lip Gloss).
Module: `github.com/chucklehead-dev/a1s`.

## Read First

Run `find docs/ -name "*.md" | sort` to see available docs, and read the ones
that bear on the task before planning:

- `docs/DEVELOPMENT.md` — project shape, commands, source layout, dependencies,
  conventions. Start here.
- `docs/ARCHITECTURE.md` — load-bearing architecture and invariants. Read it
  before changing model flow, runtime construction, fetch behavior, write-path
  handling, or stale-result guards.
- `docs/screens/` — per-screen/overlay ownership docs.
- `docs/components/` — reusable `internal/tui` component contracts.
- `docs/TESTING.md` — default tests, golden workflow, integration tier.
- `docs/CONFIGURATION.md` — flags, config files, sensitive-data boundaries.
- `docs/DOCUMENTATION.md` — documentation authoring rules.

## Workflow

- Analyze the request in the context of the current session; it may continue
  interrupted work in progress.
- For new requests: read the relevant docs, then present an execution plan as
  a list of prioritized, sequenced todo items before implementing.
- Work in small, compile-clean, conventional-commit-sized slices. Validate
  each slice before starting the next.

## Repo-Local Skills

`.agents/skills/` holds operational skills distilled from real sessions —
read the matching one before working in its area:

- `code-exploration` — WaveScope/Chiasmus-led exploration and change
  planning (and the tool-signal pitfalls: builtin-polluted hubs,
  name-collision cycle noise, verify-against-source).
- `testworld-mock` — generated worlds, the SDK mock and its smithy-fidelity
  gate, the oracle/integration pattern, swarm batches + mining.
- `bombadil-terminal` — the spec sandbox's hard constraints, property
  calibration rules, and the violation diagnosis flow.

## Validation Gates

Before any change is done:

```bash
gofmt -l ./cmd/a1s ./internal   # must print nothing
go vet ./...
go test ./...
golangci-lint run ./...         # structural budgets (see .golangci.yml)
```

The lint budgets (function length/complexity, file length) are a ratchet:
if new code trips one, split it along an ownership seam rather than raising
the budget. Grandfathered functions carry an inline `//nolint` with a reason —
shrink them, don't extend them.

`go test ./cmd/a1s -update` refreshes golden files — only when a render change
is intended; inspect the diff. The opt-in integration tier is
`go test -tags integration -race ./cmd/a1s`.

## Invariants Agents Trip On

Each of these is explained in `docs/ARCHITECTURE.md`; the short list:

- Charm v2 only. Root `View()` returns `tea.View`; key events are
  `tea.KeyPressMsg`. Do not use Bubble Tea v1 helpers or test utilities.
- Every async result handler needs a stale guard: put the discriminator
  (`gen` or `(scope, type)`) on the message and drop mismatches.
- `cmd/a1s` is the composition root. Do not carve further clusters out of it,
  and do not turn screens into independent `tea.Model`s.
- The `browse`/`mutate`/`contexts` Host facades are deliberately small and
  compile-asserted. A facade that grows beyond one-line delegations signals a
  wrong boundary, not a place for new logic.
- `internal` packages must not depend on Bubble Tea model types, start AWS
  work, persist config, or know concrete app screens. AWS SDK usage stays in
  `internal/awsclient`.
- Preserve externally visible behavior unless the task says otherwise: config
  formats, cache paths, CLI flags, keybindings, golden output, stale-guard
  semantics.
- Sensitive credentials move only through `internal/config.CredStore`. Never
  log or re-shape `credentials.yaml` handling casually, and never commit real
  account IDs, SSO URLs, or org names in tests or fixtures.
- The update dispatch order in `cmd/a1s/model_update.go` is load-bearing; do
  not reorder it without a focused test proving the new order.
- Testing altitude: assert on MODEL STATE (package tests, hegel properties,
  the testworld-oracle integration pattern) wherever the question is not
  literally about rendering. Frame-scraped Bombadil properties must tolerate
  transient frames and data coincidences — and the Bombadil spec sandbox
  cannot read env vars or files; run config is injected via the generated
  wrapper + `runconfig.ts`, read lazily in callbacks. See `docs/TESTING.md`
  and `docs/testing/bombadil/README.md`.
