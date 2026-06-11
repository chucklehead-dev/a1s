---
name: docs-author
description: Write, revise, audit, or organize project documentation for a1s. Use when asked to create docs, update docs, improve documentation structure, convert findings into durable guidance, or review docs for accuracy and maintainability.
---

# Docs Author

Use this skill when writing or revising documentation for this repository.

## Workflow

1. Run `find docs/ -name "*.md" | sort`.
2. Read `docs/DOCUMENTATION.md`; it is the authority for documentation style,
   structure, and maintenance.
3. Read any existing docs that overlap the request.
4. Inspect relevant code, tests, commands, or prior analysis before making
   factual claims.
5. Make the smallest durable documentation change that owns the information.
6. Review the diff for stale wording, duplicated guidance, unsupported claims,
   and unclear status.
7. Report what changed and whether any verification was skipped.

## Writing Guidance

- Prefer current-state guidance over historical narration.
- Name concrete files, commands, flags, functions, and invariants when they
  matter.
- Separate verified facts from recommendations or judgment calls.
- Date audits, recommendations, and other time-sensitive snapshots.
- Keep docs concise enough that future agents will actually reread them.
- Point to authoritative docs or code instead of duplicating long guidance.
- If behavior changed, update docs in the same turn when possible.

## Placement

- Use `docs/DEVELOPMENT.md` for project overview, commands, source layout,
  dependencies, and conventions.
- Use `docs/ARCHITECTURE.md` for model flow, runtime boundaries, write paths,
  stale guards, and invariants.
- Use `docs/TESTING.md` for test tiers, golden workflow, integration tests, and
  live smoke test usage.
- Use `docs/CONFIGURATION.md` for flags, config files, credentials, theme,
  keybindings, and cache locations.
- Use code comments for local invariants and rationale tied to implementation.
- Use tests for executable examples and regression knowledge.
- Use `.agents/skills/` only for agent workflows; keep skills procedural and
  refer back to `docs/DOCUMENTATION.md`.
