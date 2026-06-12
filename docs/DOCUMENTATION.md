# Project Documentation Guide

This file is the source of truth for how future agents should organize,
structure, and author documentation for this project.

## Goals

Project documentation should help a future maintainer make correct changes with
less rediscovery. Favor current-state guidance, code-grounded rationale, and
verification steps over broad background or speculative design notes.

Good documentation in this repo is:

- Accurate enough to trust during implementation.
- Short enough to reread before editing.
- Specific about files, commands, invariants, and known tradeoffs.
- Clear about whether it describes current behavior, historical analysis, or a
  proposed future change.
- Maintained when code behavior, test workflow, or architecture changes.

## Documentation Map

Use the narrowest durable home for new information.

- `docs/DEVELOPMENT.md`: day-to-day project overview, commands, source map,
  dependencies, and conventions.
- `docs/ARCHITECTURE.md`: model structure, runtime boundaries, update flow,
  write paths, stale guards, and load-bearing invariants.
- `docs/components/`: current-state references for reusable `internal/tui`
  components and their app-effect-free boundaries.
- `docs/screens/`: current-state references for `cmd/a1s` screen and overlay
  controllers.
- `docs/TESTING.md`: test tiers, golden workflow, integration tests, and live
  smoke test usage.
- `docs/testing/testworld.md`: the testworld framework — deterministic worlds,
  the smithy-faithful mock and its fidelity gate, how the test tiers compose,
  and the relationship to the Allium spec.
- `docs/testing/bombadil/`: Bombadil terminal-testing manual and project-specific
  guidance for extractors, properties, action generators, and opt-in live AWS
  fuzzing.
- `docs/CONFIGURATION.md`: flags, config files, credentials, theme, keybindings,
  and cache locations.
- `docs/live-smoke-tests.md`: manual runtime validation scenarios.
- `docs/recommendations-*.md`: dated analysis and ranked recommendations.
- `docs/archive/`: completed refactor plans, historical recommendations, and
  superseded analysis that should not drive active work.
- `docs/DOCUMENTATION.md`: documentation authoring rules.
- `specs/*.allium`: durable operator-facing behavior specifications. Keep these
  code-grounded, validate them with Allium tooling, and use open questions for
  verified ambiguities instead of burying them in final-response notes.
- `.agents/skills/`: procedural agent workflows that point back to the relevant
  docs instead of duplicating them.

Package comments and code comments hold API contracts, local invariants, and
rationale that must remain beside implementation. Tests hold executable examples
and regression knowledge.

Do not add a new document just to record transient session notes. Fold durable
guidance into an existing document, or leave it out.

## Document Types

Use these patterns unless the task clearly needs another shape.

### Current-State Guides

Use for workflow and architecture guidance that future agents should follow.

Recommended structure:

1. Title that names the subject plainly.
2. One-paragraph purpose statement.
3. Practical sections ordered by workflow, not by discovery history.
4. Commands or examples close to the guidance they verify.
5. Maintenance notes only when they prevent likely drift.

Write in present tense. Avoid recent-change narration unless the historical
sequence is necessary to understand the current rule.

### Test And Runbooks

Use for manual or live validation that cannot be fully automated. Keep them
short and high-signal.

Recommended structure:

1. Purpose and expected time cost.
2. Setup command and prerequisites.
3. Numbered scenarios with concrete steps.
4. `Expected` results for each scenario.
5. `What this covers` notes when they preserve test intent.
6. Red flags and what evidence to capture.

If a step can mutate real AWS resources, mark it optional and state the risk
clearly.

### Recommendations And Analyses

Use for dated research, audits, and ranked implementation plans. These documents
may include historical context, but they must label it clearly.

Recommended structure:

1. Title and date.
2. Source and scope of analysis.
3. Status block if items may be completed later.
4. Prioritized recommendations with file references, effort, risk, and rationale.
5. Rejected options with code-grounded reasons.
6. Verification performed.

When recommendations are implemented, update the status rather than leaving the
document to contradict the code.

When every active item in a recommendation is implemented or explicitly closed,
record the final status, verification, and any rejected or deferred extractions,
then move the document to `docs/archive/recommendations/`. Keep active
recommendation files only for work that should still drive future changes.

For refactor plans and proposed-design documents, re-read the document after
the implementation lands and compare it with the final diff. Replace stale
future-tense or superseded plan language with the implemented behavior, including
exact config keys, batch-scoped versus persistent preferences, and any error
handling decisions that changed during implementation.

## Authoring Rules

Be concrete. Name files, functions, commands, flags, cache locations, build tags,
and invariants where they matter.

Separate fact from judgment. A fact should be checkable in code or tests. A
judgment should explain the tradeoff and the conditions that would change it.

Prefer current behavior over archaeology. Historical notes are useful only when
they prevent a likely regression or explain why an obvious alternative was
rejected.

Keep wording direct. Use short sections, short paragraphs, and lists when they
improve scanning. Do not pad with introductions, motivational language, or
generic documentation advice.

Preserve project vocabulary. Use the same names as the codebase: root `model`,
screens, overlays, stale guards, pure-state tests, opt-in integration tier,
CloudControl, scope, list/detail caches, and fetch lanes.

Document constraints at the point of use. For example, if a workflow says to
change a view, put the golden-update command in that workflow rather than in a
separate catch-all section.

Avoid duplicating long content from other files. Link or name the authoritative
source, then summarize only what the reader needs at that moment.

## Structure And Formatting

Use one `#` title. Use `##` and `###` headings for major sections. Avoid deeper
heading levels unless the document is large enough to justify them.

Use fenced code blocks for commands:

```bash
go test ./...
go test -tags integration -race ./cmd/a1s
```

Use numbered lists for ordered procedures. Use bullets for unordered facts,
requirements, or examples.

Use backticks for file paths, identifiers, commands, flags, environment
variables, key names, and literal values.

Use dates for time-sensitive documents. Prefer ISO dates such as `2026-06-03`.
If a document represents a snapshot or audit, include the date in the title or
opening note.

Keep tables rare. They are useful for compact matrices, but they become hard to
maintain when prose would do.

## Evidence And Verification

Documentation changes should be checked against the repo before they are
considered done.

For most documentation edits:

```bash
find docs/ -name "*.md" | sort
```

Then read the docs that overlap the change. If the edit mentions code behavior,
also inspect the relevant code or tests.

When a document lists commands, prefer commands that have been run recently or
are already part of the maintained workflow. If you cannot run a command, say so
in the final response rather than implying it passed.

When a document describes tests, state which tier owns the behavior:

- Default `go test ./...` for pure-state and package tests.
- `go test ./cmd/a1s -update` only when intentionally accepting golden changes.
- `go test -tags integration -race ./cmd/a1s` for the minimal real-loop tier.
- Manual live smoke tests for terminal, AWS, editor, and mutation behavior that
  needs real runtime conditions.

When editing Allium specs, run both validation commands:

```bash
allium check specs/a1s.allium
allium analyse specs/a1s.allium
```

Read the structured output, not just the exit code. `allium check` may exit
non-zero for warnings or info diagnostics even when `findings` is empty.
`allium analyse` is the stricter drift/conflict signal; prefer a model with
disjoint lifecycle transitions and explicit runtime/integration surfaces over
leaving avoidable analyzer findings in place.

## Maintenance

Update documentation in the same change as behavior when possible. Stale docs are
especially harmful around:

- Test commands and build tags.
- Keybindings and configurable actions.
- Cache paths, config paths, and persisted state.
- Fetch concurrency, stale guards, and generation handling.
- AWS SSO, CloudControl, and mutation workflows.
- Golden rendering workflow and expected visible UI changes.

When removing or replacing behavior, search docs for old terms before finishing.
Use `rg` for this:

```bash
rg "oldFunction|old flag|old behavior" docs .agents
```

If a document is intentionally historical, add or update a status note instead of
rewriting it as current guidance.

## Agent Workflow

When asked to write or revise documentation:

1. Run `find docs/ -name "*.md" | sort`.
2. Read this file and any docs related to the task.
3. Inspect relevant code, tests, or prior analysis before making factual claims.
4. Present a short prioritized plan when repository instructions require it.
5. Edit the smallest set of docs that should own the information.
6. Review the diff for duplicated guidance, stale wording, and unsupported
   claims.
7. Report what changed and whether any verification was skipped.

If the task also changes agent behavior, update or add a skill under
`.agents/skills/` and keep the skill procedural. Skills should tell agents when
to read this guide, not copy the whole guide into the skill.
