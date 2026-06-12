# Fullscreen Help (`overlayHelp`)

`cmd/a1s/screen_help.go`. The `?` hotkey (rebindable: `help`) opens a
fullscreen help surface in the shell body box, replacing the former inline
expanded-footer (`help.ShowAll`) mode. The body border carries the `Help`
title; as a global screen, `<help>` REPLACES the whole breadcrumb stack (it
renders alone, not nested under the active type — see `overlayReplacesStack`).

## Behaviour

- `?` opens it from the resource list, resource detail, the contexts table,
  and over non-text-entry overlays (peek, related, grouped errors). While a
  text input or list filter is focused, `?` is typed text, as for every
  global single-char hotkey.
- `esc`, `q`, and `?` close it back to the EXACT prior surface: the overlay
  kind that was open at `openHelp` time is recorded on the screen struct and
  restored on close (`closeHelp`), so help consulted over a peek or related
  modal returns to that modal. Deliberately not `closeOverlay()`, which would
  tear down the peek chain.
- Content scrolls in a viewport when taller than the body (short terminals).

## Content

Grouped sections, each a list of `<key> description (constraint note)` rows:

- **General** — movement/marking/filter (with the `!`/`re:`/`~` mode note),
  sort digits, command palette, prompt history, help, quit.
- **Resource Table** — YAML, copy, columns (with the `t` tag-form note),
  related + peek, refresh, prefetch, save/export, create/edit/delete, tags,
  errors.
- **Service-specific sections** — DATA-DRIVEN from `helpServiceSections`:
  one `helpSection{title, rows}` per service, one `helpRow` per hotkey.
  Adding a service hotkey is one row literal there and nothing else.
  Currently: CloudWatch & CloudTrail (logs/follow/history/`:changes`),
  EC2 (SSM session), and Lambda (invoke).

Bindings render from the live `keys.Map` (`m.browse.Session.Keys`), so config
rebinds show the user's keys. When read-only mode is active, the banner
"mutating actions disabled: read-only mode" leads the content.

## Layout

Sections render two columns when both rendered columns plus the gap fit the
body width, measured per column (each column aligns its own key-hint width).
Below the threshold a section falls back to one column — the second column
is all-or-nothing, never half-drawn. Sections pack densely (the heading rule
is the separator) so every section stays above the fold at the standard
size. Goldens: `testdata/help/standard.golden` (100×30, two-column),
`testdata/help/narrow_60.golden` (60×44, one-column),
`testdata/help/readonly.golden` (gate banner).

## Maintenance

- Keep `helpScreenContent` a pure read of the model: it runs inside `view`.
- New global hotkeys belong in one of the grouped sections; service-gated
  hotkeys go in the `helpServiceSections` table with a constraint note.
