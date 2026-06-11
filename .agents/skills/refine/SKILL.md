---
name: refine
description: Refine LLM workflow based on learnings from this session.
---

Think about what we learned during the session. Focus on session memory analysis and minimal file reading to avoid LLM context window overflow. read the documentation, and refine things that you have learned during this session.

Create a todo list to track the refining process:

- Run `find docs/ -name "*.md" | sort` to see available docs.
- Read documentation on how to write documentation.
- Create todo items for new knowledge and guidelines we discovered

## Workflow

1. Start from the session memory and final diffs; do not rediscover the whole
   repository unless a specific fact needs checking.
2. Run `find docs/ -name "*.md" | sort`.
3. Read `docs/DOCUMENTATION.md` and only the local skill/doc files that could
   own the new guidance.
4. Create a todo list for the refine work.
5. Preserve durable workflow knowledge in the narrowest owning file. Use docs for
   maintainer-facing guidance and `.agents/skills/` for agent procedure.
6. Do not add transient session notes. Turn repeated or future-useful lessons
   into procedural guidance.
7. When a lesson exposes a reusable agent workflow with no clear existing owner,
   consider creating a new project-local skill instead of stretching an unrelated
   doc or skill.
8. Review the diff and report any validation that was skipped.

## Skill Creation Guidance

Create or update a project-local skill when the session produced reusable agent
procedure that future work should invoke directly. Prefer updating an existing
skill if one already owns the workflow. Create a new skill when all of these are
true:

- The behavior is procedural and reusable across likely future tasks, not just a
  one-off project fact or transient session note.
- The behavior is agent-facing, such as a repeatable tool sequence, audit
  workflow, test triage process, or implementation pattern.
- The workflow has a clear trigger phrase that belongs in skill frontmatter.
- No current doc, spec, or `.agents/skills/` entry is the narrow owner.

Do not create a skill just to preserve current product behavior, architecture
facts, or dated recommendations. Put those in the appropriate docs or specs.

When creating a skill:

- Use the `skill-creator` workflow and initialize the skill under
  `.agents/skills/<skill-name>` for repo-local behavior.
- Keep `SKILL.md` concise. Put only essential procedure in the skill body, and
  add `scripts/`, `references/`, or `assets/` only when they directly support
  repeated execution.
- Make the frontmatter `description` include when to use the skill; that is the
  primary trigger surface.
- Preserve literal `$skill-name` strings in generated prompts and metadata, and
  watch for shell expansion when invoking scaffold scripts.
- Validate with
  `python3 ~/.codex/skills/.system/skill-creator/scripts/quick_validate.py .agents/skills/<skill-name>`.
- If `.agents/skills/` is blocked by the sandbox, request approval for that
  project-local path instead of creating the skill in a different location.

## Guidelines To Preserve

- For Allium/spec work, run both `allium check` and `allium analyse`; distinguish
  `findings` from warnings and info diagnostics.
- If the analyzer reports a conflict that the checker does not, prefer modelling
  the lifecycle more explicitly over relying on a guard the analyzer cannot prove.
- Surface runtime or integration events explicitly when otherwise-valid rules
  appear unreachable to `allium analyse`.
- When code and docs expose a real ambiguity, capture it as an Allium
  `open question` or a dated recommendation, not only in the final response.
