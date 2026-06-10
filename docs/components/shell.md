# Shell Component

Package: `internal/tui/shell`

`shell` contains pure layout helpers for the k9s-style frame used by
`cmd/a1s/shell_view.go`: fixed-height scope header, optional single-line prompt
box, bordered body box, and two-line footer.

## Responsibilities

- Render fixed-size header fields and caller-provided action hint rows.
- Render a one-line bordered prompt.
- Render bordered body regions with Lip Gloss standard borders and optional
  centered title text composited over the top border.
- Render footer breadcrumbs or a centered toast, an optional right-aligned
  activity label, and a final help line.
- Fit or truncate lines to the caller-provided width.
- Apply caller-provided header label/value/logo styles and caller-provided body
  and prompt border colors.

## Caller Responsibilities

The root model owns active scope values, action vocabulary, command prompt
text, screen bodies, status/toast text, loading activity text, and routing.
`shell` is intentionally effect-free and does not inspect AWS or config state.

The root model also chooses which help belongs in the header versus footer and
formats header action hints before passing them to `shell`. Hotkey labels and
descriptions are rendered as aligned text columns so overflow rows keep both the
hotkey and description columns stable.

Breadcrumb segment styling is supplied by the app. The default app style uses a
light orange breadcrumb background with dark text, while shell only receives the
already-rendered breadcrumb text.

Loading/fetching activity text is also supplied by the app. Shell only truncates
and right-aligns it on the breadcrumb row.

`model.propagateSize` reserves shell chrome before sizing screens: four header
rows, three prompt rows when the command prompt is visible, two body-border
rows, and two footer rows. Screens receive the inner body width and height.
