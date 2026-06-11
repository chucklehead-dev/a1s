---
name: bombadil-terminal
description: Write, run, and troubleshoot Bombadil terminal property tests for a1s — specs, extractors, properties, action generators, swarm runs, and violation diagnosis. Use when touching tests/bombadil or chasing a Bombadil violation.
---

# Bombadil Terminal Testing (a1s)

Authoritative runbook: docs/testing/bombadil/README.md. This skill is the hard-won operational layer.

## Hard constraints (verified, will bite you)

1. **The spec sandbox exposes NO `process.env` and NO `require`/`fs`** — at load AND evaluation time. Env-var configuration silently never reaches a spec. Run config (profile, action seed, the oracle CONTENT) is injected by a generated wrapper spec calling `setRunConfig()` (lib/runconfig.ts) and must be read **lazily inside callbacks** — ESM hoisting evaluates the real spec's modules before the wrapper body runs.
2. **Resize capture race (upstream)**: post-Resize frames can carry U+FFFD-damaged runes and stale row tails the app never emitted. Keep `A1S_BOMBADIL_NO_RESIZE=1` for batches until fixed; issue draft at docs/testing/bombadil/upstream-resize-race.md.
3. Use the source-built `bombadil` from PATH (wrappers skip node_modules/.bin); never `go run ./cmd/a1s` as the test binary.

## Property calibration rules

Extractors are reverse-parsers of rendered text. `always`-properties over scraped frames must:
- Guard on `frameSettled()` (header + closed body box) — half-painted frames prove nothing.
- Tolerate truncation: ellipsis-cells match oracle values by prefix, never byte equality.
- Distinguish **data from chrome**: a `LifeCycleState` cell rendering `deleting` is not mutation progress — anchor detectors on the status line or other unambiguous chrome.
- Never let chrome leak into data: stop row scans at the body's bottom border; substring-filter placeholders (`loading…` arrives clipped as `oading…`).
- Allow legitimate state evolution: multi-type worlds switch types via the palette; assert membership in the world's set, not frozen startup values.
Safety/termination properties stay unguarded — they must hold on every frame.

## Running and diagnosing

```bash
A1S_BOMBADIL_SWARM_PROFILE=swarm A1S_BOMBADIL_SWARM_SEED=7 bash tests/bombadil/run-sdk-mock.sh
```
Per-run artifacts: scenario/oracle JSON, aws-mock call log + CheckCalls report, trace.jsonl, bombadil.log (the violation text). Diagnosis order: read the violated property's frame dump in bombadil.log → **the frame decides** whether it's an app bug, an extractor bug, or property over-assertion. History here: eight harness bugs to zero app bugs — suspect the harness first, but always verify against the frame.

Failures must be reproducible: re-run with the same seeds; one-off flakes are usually frame-timing and need a calibration fix, not a retry loop.
