# Related-Resource Peek Overlay

Code: `cmd/a1s/screen_peek.go` (overlay `overlayPeek`).

A peek is a read-only YAML view of a RELATED resource: enter on a jumpable
row of the [related-references overlay](related.md) fetches the target by its
primary identifier and renders it with the detail screen's machinery
(`browse.DetailScreen` per stack entry), under a `peek N · <type>` breadcrumb.

## Ownership

- `model.peeks` is a stack; the registry adapter always routes to the top
  entry. `model.peekSeq` issues the per-peek token.
- The fetch runs in the SOURCE row's origin scope (same credential/region,
  v1) through `priorityDetailGetterForScope`, as a direct command
  (`peekDetailCmd`) — the streamed fetch pipeline is type-bound to the active
  browse session, which a peeked resource deliberately is not. Results are
  cached under the peeked (scope, type, identifier) so re-peeks are instant.
- Stale guard: results carry the peek token; the handler drops any token no
  longer on the stack (popped peek, abandoned chain). See the known-exceptions
  list in `docs/ARCHITECTURE.md`.
- Esc pops one level; the last pop returns to the unchanged browse surface.
  `closeOverlay()` clears the whole stack, so stray full-close paths (e.g. an
  interposed error modal) cannot leave an orphaned chain.
- `o` on a loaded peek chains: it opens the related-references overlay seeded
  from the peeked resource's raw Properties (already in hand — no fetch), and
  esc from that overlay returns to the peek.
- Refresh (`ctrl+r`) is swallowed: the detail screen's refresh path re-fetches
  through the ACTIVE browse type, which a peeked resource is not (v1).

## Breadcrumbs

Crumbs are DERIVED on every frame from `m.state` + `m.overlay` + the peek
stack (`shellBreadcrumbs`) — never stored, per the load-bearing "no stored
breadcrumb" rule in `docs/ARCHITECTURE.md`. The trailing crumbs over the
type crumb are:

- `<type> <related>` — the related modal over the list or detail. On the
  detail view `<related>` REPLACES `<yaml>`.
- `<type> <peek> <T>` — an open peek; `<peek>` replaces `<related>` and `T`
  is the TOP of the stack: the peeked type's command alias when one is
  configured, else the full type name.
- `<type> <peek> <T> <related>` — the chained related modal over a peek
  appends its crumb to the right.

Chain rendering rule: chained peeks REPLACE the rightmost type crumb (the
trail never grows with depth — `... <peek> <T1>` becomes `... <peek> <T2>`),
and esc restores the previous peek's crumb as the stack unwinds. Depth is
shown by the peek body's own `peek N · <type>` line, not by the crumbs, so
the trail stays bounded at any chain length.

## Boundaries

The active browse target never changes: no scope/type/generation writes, no
list mutation, no persisted state. Peeked resources are read-only — no edit,
delete, or refresh verbs.

## Tests

`cmd/a1s/screen_peek_test.go`: jump from a related row, origin-scope and
browse-target invariants, secondary-key refusal, token stale guard (foreign
token, popped peek), in-body fetch error, chaining, and esc unwinding.
Golden: `cmd/a1s/testdata/peek/loaded.golden`.
