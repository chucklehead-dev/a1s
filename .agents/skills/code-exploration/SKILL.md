---
name: code-exploration
description: Explore, plan, and scope changes in this repo using the wavescope-mcp and chiasmus MCP tools instead of grep sweeps and bulk file reads. Use when orienting in unfamiliar code, picking review order, finding seams for a refactor, or estimating blast radius.
---

# Code Exploration With WaveScope + Chiasmus

Lead exploration with the MCP tools; verify with targeted source reads. Never act on a tool signal you have not confirmed in the source — the tools prioritize attention, they do not prove anything.

## Workflow

1. **Orient**: `chiasmus_map` (mode=overview, cache=true) before any bulk file reads — per-file headlines, exports, signatures. Answers "what is in this package" without opening files. `mode=symbol` finds definers/callers/callees of one name.
2. **Prioritize**: `get_important_positions` (directory scope first, then file) finds structurally salient regions. `get_entropy_bands` ranks files by irregularity (total bit cost tracks size×density; riceK at scale 1 flags dense fine-grained texture). `get_complexity_heatmap` (use lossy_bits 4) gives per-line scores — but its output is huge; take the band summary and a few peaks, don't read the whole vector.
3. **Couple**: `chiasmus_graph` with analysis=communities/hubs/impact for blast radius and extraction order. Always pass the full relevant file set — partial sets distort the graph.
4. **Verify**: read the actual code at every location you intend to change. Sed/Read the specific ranges, not whole files.

## Pitfalls observed in this repo

- **Hubs are polluted by Go builtins** (`len`, `append`, `make` dominate degree counts). Ignore them; the real hubs are app symbols like `SetStatus`/`Update`.
- **Cycle output is name-collision noise** when packages share short names (`New`, `Render`, `Update`, `open`). Treat `cycles` results as untrustworthy without source confirmation; in practice they have all been false positives here.
- **Dense ≠ bad**: the highest-coefficient region ever found here was a mode-registry table — regular, deliberate, and useful as a navigation index. Entropy says "look here", not "fix this".
- **Metrics in commits/docs**: cite exact numbers only to justify prioritization, never as proof a change is correct.

## Planning changes

- For refactors, find ownership seams (what state a block reads/writes) rather than line-count splits; pure code motion should leave behavior byte-identical and tests untouched.
- This repo's architecture invariants live in docs/ARCHITECTURE.md and AGENTS.md — read both before proposing structural change; several "obvious" refactors (transition helper, further cluster carves) are documented as deliberately rejected.
