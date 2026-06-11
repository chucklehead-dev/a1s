---
name: tui-mockups
description: Generate or revise k9s-style terminal UI mockups for a1s. Use when asked for text mockups, layout approval artifacts, candidate terminal goldens, or screens derived from PNG/GIF/reference TUI captures.
---

# TUI Mockups

Use this skill for approval-oriented terminal mockups before implementing visible
TUI changes.

## Workflow

1. Inspect the available references without rediscovering the whole repo:
   `find .tmp/ui-reference -maxdepth 3 -type f | sort` when the directory
   exists, and check any current `.tmp/ui-reference/mockups/` edits first.
2. Keep mockups reproducible. Prefer a generator such as
   `.tmp/ui-mockups/generate.js` over hand-editing generated `.txt` files.
3. Generate into `.tmp/ui-mockups/<cols>x<rows>/`, preserving the requested
   terminal size. Use `120x40` when the reference set was captured at that size.
4. Add or update generated `INDEX.md` and `STYLE.md` so reviewers can navigate
   the candidate screens and see the current layout rules.
5. Validate every generated `.txt` file for exact row count and maximum column
   width. Also search for accidental `...` truncation in approval-critical
   tables.
6. Spot-check the screens mentioned by the user plus one representative
   resource, loading, modal, and skeleton screen when those classes changed.
7. Treat `.tmp` mockups as scratch approval artifacts unless the user explicitly
   asks to promote them into tracked goldens or implementation docs.

## Design Rules To Preserve

- User-edited reference mockups are stronger than earlier generated samples.
  Incorporate their implied layout, data model, workflow, and hotkey changes.
- Keep the shell stable: fixed-height header, left context block, center-flexible
  hotkey block, right-aligned logo block, flexible bordered primary table, and
  fixed footer.
- Footer breadcrumbs sit directly below the table border. Toasts render on the
  same footer row, centered on a higher layer with a small horizontal margin.
- Modal keymaps may replace page keymaps in the header while the modal owns
  focus. Put buttons inside the modal, not in duplicated modal footer text.
- Render modified hotkeys literally, such as `shift+r`, instead of relying on
  uppercase letters.
- Use marks for multi-selection in k9s-style tables. For group-context create
  flows, choose a child `RegionContext` in a modal before opening `$EDITOR`.
- Model column picking as one table: marked rows are visible columns and row
  order is display order.
- Move loading, fetching, fanout, and detail progress into footer toasts unless
  the body content itself is the thing being inspected.

## Validation Snippet

```bash
node -e 'const fs=require("fs"),p=".tmp/ui-mockups/120x40";let bad=[];for(const f of fs.readdirSync(p).filter(f=>f.endsWith(".txt"))){const s=fs.readFileSync(`${p}/${f}`,"utf8").replace(/\n$/,""), lines=s.split("\n"), max=Math.max(...lines.map(l=>l.length)); if(lines.length!==40||max>120) bad.push(`${f}: lines=${lines.length} max=${max}`);} if(bad.length){console.log(bad.join("\n")); process.exit(1)} console.log("all txt mockups are 40 lines and <=120 columns");'
rg -n "\\.\\.\\." .tmp/ui-mockups/120x40/*.txt
```
