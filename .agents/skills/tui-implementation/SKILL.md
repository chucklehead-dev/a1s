---
name: tui-implementation
description: Implement and verify a1s terminal UI behavior, layout, hotkey, prompt, modal, palette, table, resource-list, filtering, scrolling, or styling changes.
---

# TUI Implementation

Use this skill for concrete terminal UI changes in `cmd/a1s` or reusable
`internal/tui` components. Keep product behavior in `docs/screens/`,
`docs/components/`, and `specs/a1s.allium`; keep this file procedural.

## Required Reading

1. Run `find docs/ -name "*.md" | sort`.
2. Read `docs/DOCUMENTATION.md`.
3. Read the affected screen docs in `docs/screens/` and component docs in
   `docs/components/`.
4. For behavior changes, read the related `specs/a1s.allium` section before
   patching. Use Allium `open question`s for verified ambiguity.

## Workflow

1. Classify the change as routing, table state, prompt/modal overlay, styling,
   async fetch/export, persistence, or spec/docs alignment.
2. Inspect the owning screen first. Prefer existing helpers in `cmd/a1s` and
   `internal/tui` before adding another local rendering or key-handling shim.
3. Keep reusable components app-effect-free. Components may own local state,
   sizing, rendering, cursor/selection, and typed intent; they must not write
   config, start AWS calls, mutate root routing, or know concrete screens.
4. Preserve visible behavior unless the request changes it. When behavior does
   change, update the owning screen/component doc and `specs/a1s.allium` in the
   same slice.
5. For tables, keep logical row state separate from presentational windows,
   filtering, and fitted widths. Selection, marks, export, detail patching, and
   cache keys should continue to operate on the full logical row.
6. When the same table or loader behavior recurs across resources,
   credentials, regions, and SSO role flows, add the narrowest shared helper
   before migrating an entire workflow into a generic component. Keep
   app-specific conventions such as marked-row-or-cursor fallback selection and
   context-loader progress in `cmd/a1s`; move only app-effect-free table state,
   cursor/selection mechanics, and rendering safety into `internal/tui`.
7. For prompt and modal work, treat overlay state as routing state. Global
   hotkeys should be explicit about whether they are active beneath a prompt,
   suppressed by text entry, or blocked by a modal.
8. When changing footer-error behavior into a modal, register a real overlay and
   route errors through the root model rather than rendering an ad hoc box in a
   screen. Preserve specialized recovery overlays, such as grouped listing
   errors, delete-batch failures, and editor validation loops, unless the task
   explicitly changes those workflows.
9. For visual polish, use Lip Gloss, Bubble Tea, and Bubbles primitives where
   they fit. Prefer the app's ANSI16 style helpers and shared table styles over
   screen-local color or row-highlight decisions.

## Validation

Use the narrowest validation that covers the changed surface:

```bash
go test ./cmd/a1s
go test ./...
```

When visible output intentionally changes:

```bash
go test ./cmd/a1s -update
go test ./cmd/a1s
```

For scrolling or table-replacement bugs, add a regression that exercises the
cursor past the first viewport and asserts the rendered selected row remains
visible after rows or columns are rebuilt. Cursor index assertions alone are not
enough; `bubbles/table` viewport offset can become stale after data replacement.

For error-modal or overlay-routing changes, include both pure state assertions
for overlay fields/close keys and a golden for the visible frame. Keep generated
fixed-width golden padding intact; use repo attributes or focused checks instead
of trimming snapshots.

When behavior changes operator-visible contracts:

```bash
allium check specs/a1s.allium
allium analyse specs/a1s.allium
```

Read Allium structured output. `allium check` may exit non-zero for warnings or
info diagnostics even when `findings` is empty.

Use Bombadil for real terminal behavior that pure-state tests cannot prove,
especially resize recovery, prompt/modal routing, stale terminal rows, and
read-only live browsing.
