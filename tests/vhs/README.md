# VHS demo recordings

Tapes live in `tapes/`; GIFs are written to `docs/demo/`.

## Recording

Start the demo world and record all tapes in one pass:

```
tests/vhs/record-all.sh
```

Or record a single tape:

```
tests/vhs/start-demo-world.sh
vhs tests/vhs/tapes/browse.tape
tests/vhs/stop-demo-world.sh
```

`related.tape` uses a separate world:

```
tests/vhs/start-related-world.sh
vhs tests/vhs/tapes/related.tape
tests/vhs/stop-related-world.sh
```

## Required fonts

Every tape sets:

```
Set FontFamily "JetBrains Mono,Noto Color Emoji"
```

VHS renders via headless Chromium/xterm.js. The font stack must be installed on
the recording host or the glyphs below will show as tofu boxes.

**JetBrains Mono** — the primary monospace face. Install from
https://www.jetbrains.com/lp/mono/ or your package manager
(`fonts-jetbrains-mono` on Debian/Ubuntu).

**Noto Color Emoji** — required for the three emoji a1s emits in its prompts:

| Glyph | Codepoint | Where                                                  |
|-------|-----------|--------------------------------------------------------|
| 🍖    | U+1F356   | Filter prompt (`/`) — `internal/app/browse/screen_filter.go:111`      |
| 🔎    | U+1F50E   | Detail search bar — `internal/app/browse/screen_detail_search.go:119` |
| 🥩    | U+1F969   | Resource-type picker (`:`) — `cmd/a1s/screen_resourcetype.go:235`     |

Install Noto Color Emoji from https://fonts.google.com/noto/specimen/Noto+Color+Emoji
or your package manager (`fonts-noto-color-emoji` on Debian/Ubuntu).

After installing new fonts, refresh the font cache:

```
fc-cache -fv
```

## Verifying glyph coverage before re-recording

Confirm both fonts are visible to fontconfig:

```
fc-list | grep -i "JetBrains"
fc-list | grep -i "Noto Color Emoji"
```

Both lines must produce output. If either is missing, install the font and run
`fc-cache -fv` before running `record-all.sh`.

## Validating tape syntax

```
vhs validate "tests/vhs/tapes/*.tape"
```
