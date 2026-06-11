---
name: testworld-mock
description: Operate and extend the internal/testworld harness — deterministic AWS-like worlds, the local SDK mock, swarm feature-vector scenarios, the oracle pattern, and trigger/suppressor mining. Use when writing tests against generated worlds, extending the mock with new AWS operations, or running/diagnosing swarm batches.
---

# Testworld Worlds And The SDK Mock

`internal/testworld` generates deterministic AWS-like worlds (`gen-scenario`) and serves them through a local mock (`aws-mock`, or in-process via `NewMockHandler` + httptest). docs/TESTING.md and docs/testing/bombadil/README.md are the authoritative references; this is the operational quickstart.

## Worlds

- `Generate(GenerateOptions{Seed, Profile, ...})` — profiles include curated ones (list-basic, group-errors, demo, …) and `swarm`, which draws a `SwarmFeatures` vector from the seed (pagination, transient throttles, permanent denial, multi-region, many types/rows). Pin vectors with `Features:` for deterministic tests; `demo` gives photogenic identifiers.
- Every world carries an **Oracle** (identifiers, columns, aliases, active scope) — assert against it, not against rendered frames or hardcoded fixtures.
- `Materialize(dir, world)` writes scenario.json, oracle.json, a complete v3 config, and AWS profile files.

## The mock

- Models only what the app uses. Adding an operation: route it in `mock.go` dispatch (or the restJson1 path table for SSO), implement against the world, and respect `MockError` matching (`Times: N` = transient, fires N times; modeled errors count as **Matched** calls).
- **Smithy fidelity gate (non-negotiable)**: response shapes derive from the generated aws-sdk-go-v2 types (Output structs, `types` enums); never invent fields. Every modeled operation must round-trip through the REAL generated SDK client in `mock_test.go` — that round-trip through the generated deserializers is the proof of wire fidelity. Where direct struct marshalling lies (restJson1 camelCase, epoch timestamps), build explicit maps but derive each key from the generated type and document the divergence.
- Mutations rewrite world rows copy-on-write under `mu`; any new row reads must hold the mutex.

## The oracle/integration pattern (highest-signal end-to-end tests)

`cmd/a1s/vt_swarm_test.go`: real `tea.Program` + real SDK clients (endpoint env vars → httptest mock) + final-MODEL-state assertions against the oracle. Prefer this over frame scraping for any end-to-end data-correctness question. Pace interactions against the loaded frontier (a key-press burst stalls at unloaded pages).

## Swarm batches and mining

```bash
A1S_BOMBADIL_NO_RESIZE=1 A1S_BOMBADIL_SWARM_PROFILES=swarm \
A1S_BOMBADIL_SWARM_SEEDS=$(seq -s, 1 50) bash tests/bombadil/run-sdk-mock-profiles.sh
go run ./internal/testworld/cmd/mine-swarm --runs <output-root>
```

Each run records its identity (seed → world features + action subset, re-derivable via `internal/testworld/swarmvector.go`); the miner ranks features by failing-vs-passing presence (triggers/suppressors). Small batches are noisy — prefer more seeds. Per-run `bombadil.log` holds the violation text; the captured frame decides whether the bug is app, extractor, or property.
