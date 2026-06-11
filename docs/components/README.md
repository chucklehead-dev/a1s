# TUI Components

This directory documents reusable Bubble Tea component packages under
`internal/tui`. These components are local building blocks used by `cmd/a1s`
screens. They are not independent app screens and must not own AWS work,
configuration persistence, root-model routing, or app-specific command
semantics.

## Boundary

Reusable components may wrap Charm v2 primitives such as `bubbles/table`,
`bubbles/list`, and `bubbles/textinput`. They may own local interaction state,
layout sizing, and rendering for that state.

Callers in `cmd/a1s` still own:

- root `model` mutation;
- `tea.Cmd` factories for AWS, config, editor, and cache work;
- screen and overlay routing;
- validation and domain-specific error messages;
- keybinding vocabulary and help text.

## Components

- [`selection`](selection.md): generic marked-row state for ordered key sets.
- [`tableview`](tableview.md): keyed table wrapper with safe row/column
  replacement and marks.
- [`palette`](palette.md): compact filtered list palette with app-owned
  selection semantics.
- [`form`](form.md): named text-input collection for small modal forms.
- [`prompt`](prompt.md): single-line command prompt with inline completion.
- [`shell`](shell.md): fixed-height header, bordered prompt/body, and footer
  layout helpers.
- [`modal`](modal.md): bounded bordered modal frame.
- [`chart`](chart.md): render-only sparkline/grid wrapper for metric series.

## Adding Components

Add a component under `internal/tui` only when it removes repeated TUI-local
state or creates a stable seam for future screens. Keep the package small and
app-effect free. If a component needs to know about AWS scopes, resource
types, config files, or concrete screens, keep that behavior in `cmd/a1s`
instead.

New components should have focused unit tests in the same package. If the
component touches table shape, cursor movement, or row selection, include tests
that exercise empty data, cursor clamping, and preserved marks.
