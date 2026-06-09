# Palette Component

Package: `internal/tui/palette`

`palette.Model` is a compact wrapper around `bubbles/list.Model` for filtered
picker surfaces. It owns list interaction state and rendering while leaving
selection semantics and app effects to the caller.

## Responsibilities

- Build compact list-backed palettes with optional descriptions and filtering.
- Start in filtering mode for type-ahead workflows.
- Preserve input order during filtering when requested.
- Select a row by index without exposing the wrapped list.
- Expose selected, visible, and filtered list state to the screen.
- Delegate update and view behavior to the wrapped list.

## Caller Responsibilities

Screens own item types, command grammar, selected-item handling, aliases,
status messages, AWS/config effects, and navigation. The palette must not know
about resource types, credentials, scopes, groups, or built-in command meanings.

## Current Consumers

- `cmd/a1s/screen_create_target.go` uses `palette.Model` for the group-create
  target picker.

The command/resource-type prompt is not a palette. It uses
`internal/tui/prompt` plus app-local command/resource candidates so it can stay
single-line with inline completion and no hidden list state.

The column picker is not a palette. It uses a local `bubbles/table` because its
state is an ordered mark table with a required implicit `Identifier` row.

Tests live in `internal/tui/palette/palette_test.go`.
