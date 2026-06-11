---
name: structural-refactor
description: "Audit and refactor code structure with WaveScope and Chiasmus. Use when Codex is asked for architecture overviews, poor design pattern or code-structure audits, complexity or coupling hotspot analysis, LLM-maintainability improvements, component extraction plans, or staged behavior-preserving structural refactors."
---

# Structural Refactor

Use this skill to turn broad architecture concerns into source-grounded findings,
ranked recommendations, and small refactor slices that preserve behavior.

## Workflow

1. Establish scope from the user request, current branch, docs, and recent diffs.
   Prefer `rg --files`, targeted `rg`, and the relevant docs before broad file
   reads.
2. Use WaveScope to find structural hotspots:
   - `get_important_positions` at repo, directory, or file scope to locate
     important regions.
   - `get_entropy_bands` on candidate files to rank irregular structure.
   - `get_complexity_heatmap` to choose exact regions for manual review and
     extraction.
3. Use Chiasmus to map coupling and blast radius:
   - `chiasmus_map` for compact file and symbol outlines.
   - `chiasmus_graph summary`, `cycles`, `hubs`, `communities`, `path`, and
     `impact` when dependencies, layering, or extraction order matter.
4. Validate tool signals against source. Treat WaveScope metrics as prioritizing
   evidence and Chiasmus graphs as scoped models that can be distorted by partial
   file sets or repeated short symbol names.
5. Produce a staged plan before editing unless the user has already approved
   implementation. Plan the work as a sequence of discrete
   conventional-commit-bounded chunks. Each slice should name the target files,
   ownership boundary, behavior preserved, validation gate, and likely
   conventional commit scope/message.
6. Implement incrementally. Keep app effects, persistence, I/O, and routing at
   existing boundaries unless the requested refactor explicitly changes them.
   Finish and validate one commit-sized slice before starting the next when the
   user has asked for WIP commits or the refactor spans multiple concerns.
7. Re-run the narrowest meaningful tests, plus formatting or docs checks when
   relevant. Report skipped validation.
8. Always include logical next steps. After an audit, plan, implementation
   slice, or cleanup recommendation, identify the next most useful small action
   that follows from the current evidence. Prefer one or two commit-sized
   options with target files, rationale, validation, and whether they should be
   done now or deferred. If no useful next step exists, say that explicitly and
   explain why the refactor thread is complete.

## What To Look For

- Responsibility concentration: large files or functions that mix rendering,
  input handling, persistence, side effects, validation, and domain rules.
- Repeated local state machines that could become reusable components.
- Implicit coupling through global state, root models, singleton clients, or
  untyped event strings.
- Refactors that merely split files without clarifying ownership or contracts.
- Components that should emit intent instead of performing app-specific effects.
- Architecture documents or recommendations that drift from the final diff.

## WaveScope Practice

- Start wide, then zoom in. Use directory or file `get_important_positions`
  before reading every candidate file.
- Use entropy and heatmap values to decide review order. Record exact numbers in
  durable recommendations only when they justify prioritization.
- Use `query_wavelet_context` or summaries around peaks when a file is too large
  to read linearly.
- Re-check the most important files after a major split when the user asked for
  an architecture outcome, but do not present metric movement as proof of
  correctness.

## Chiasmus Practice

- Prefer `chiasmus_map overview` before bulk reads when the codebase has many
  files in a supported language.
- Use graph analyses on a deliberately scoped file set. Expand the set when
  source reads show important callers or callees are missing.
- Use `cycles`, `hubs`, `communities`, and `impact` to find coupling boundaries;
  use `path` and `reachability` to answer specific dependency questions.
- Use `chiasmus_formalize` or `chiasmus_verify` only for small decisions such as
  extraction ordering, dependency constraints, or policy contradictions. State
  what the model proves and what source facts remain assumptions.

## Refactor Rules

- Preserve externally visible behavior unless the user explicitly asks to change
  it: config formats, cache paths, CLI flags, keybindings, golden output, stale
  guards, and service semantics.
- Prefer local component seams that match existing framework patterns. For TUI
  work, reusable components should own local state, update, sizing, and view, and
  report typed intent back to the app.
- In TUI refactors, check the local Charm APIs before preserving custom
  rendering or interaction shims. Prefer Lip Gloss, Bubble Tea, and Bubbles
  primitives for borders, compositing, sizing, filtering, and table updates; keep
  custom helpers only when they add a small, tested behavior the framework does
  not provide.
- Do not keep a reusable component as hidden compatibility state for a surface
  that no longer renders that component. For prompt-only command surfaces, use
  explicit app-local candidates and pure matching helpers instead of a hidden
  palette/list model.
- When repeated table-shape replacement is the issue, add a narrow safe helper
  before migrating an entire workflow into a generic table component. Full
  component migration should simplify ownership, not hide screen-specific row or
  mark semantics.
- Keep reusable packages free of app-specific side effects. They should not write
  config, start network calls, mutate root routing, or know concrete app screens.
- Treat commit boundaries as part of the refactor design. Prefer small slices
  that can each pass focused validation and become one conventional commit, such
  as `refactor(tui): share context loader progress state` followed by
  `refactor(tui): share marked row fallback selection`, rather than a mixed
  structural grab bag.
- Before committing a refactor slice, inspect `git diff --cached --stat` and
  `git diff --cached --name-only` to confirm the staged set matches the slice.
  Exclude scratch, debug, generated experiment, or unrelated dirty files unless
  the user explicitly asks to include them.
- Add tests at the same boundary as the refactor: pure unit tests for extracted
  state machines, property tests for cursor/selection invariants, and golden or
  integration checks only when rendering or runtime behavior changes.
- Update dated recommendations after implementation so they describe what
  landed, what remains, and how it was validated.
- When a dated recommendation is fully closed, update current component/screen
  docs first, record deliberate non-extractions as explicit decisions, include
  verification performed, then move the completed recommendation to
  `docs/archive/recommendations/`.

## Output Shape

For audits, lead with prioritized findings and file references, then give a
sequenced plan and the next logical cleanup or decision point. For
implementation work, keep progress tied to plan items and finish with files
changed, validation run, residual risk, and the next logical small slice if any
remains.
