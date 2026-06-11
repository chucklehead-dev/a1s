# DRAFT — upstream issue for github.com/antithesishq/bombadil

Status: ready to file, NOT yet posted. This is a draft for the maintainer to
review and submit; nothing here has been sent upstream. Fill in the Bombadil
commit/version placeholders before filing.

---

## Title

`terminal test`: post-Resize frame captures contain U+FFFD-damaged runes and
stale/duplicated row tails the app never emitted

## Summary

With the experimental terminal emulation (`bombadil terminal test
--specification …`), frames captured immediately after a generated `Resize`
action intermittently contain content the application under test never wrote:

- U+FFFD replacement characters in the middle of box-drawing borders —
  consistent with multi-byte UTF-8 runes being split across capture/read
  boundaries and decoded independently;
- stale line tails from the pre-resize frame glued onto repainted rows, and
  whole duplicated table rows in the parsed grid;
- the bottom-right border corner wrapped onto a line of its own, and two `>`
  cursor rows visible at once.

Extractors then parse the damaged frame and `always`-properties fire false
violations. The violating frames in our traces ALWAYS follow a `Resize`
action and always show the same damage signature.

## Why we believe this is the capture layer, not the app

- The app under test (`a1s`, a Bubble Tea v2 TUI) terminates every frame line
  with an explicit clear-to-end-of-line (`ESC[K`). This is pinned by a Go
  regression test (`cmd/a1s`'s `TestFrameClearsTerminalLineSuffixesAfterRootJoin`
  asserts every line of the fully joined root frame ends with `\x1b[K`), so a
  stale tail surviving a repaint cannot come from the app's own output.
- U+FFFD never appears in the app's output at all; it appears mid-border in
  captures, exactly where a multi-byte box-drawing rune (e.g. `─`, `│`, `┘`)
  would sit.
- The damage reproduces on any binary: we observed identical signatures on
  two branches whose rendering code was byte-identical, and on builds where
  the implicated screen's row-building logic was independently verified
  (deduplicating correctly) by unit tests.
- The same specs run clean — across many seeds — once resize actions are
  excluded; no other action type produces the signature.

## Reproduction

Repro uses the a1s repository's hermetic SDK-mock spec (real binary, local
mocked AWS, no credentials) with resize actions enabled and weighted high
(the `resize-overlay` profile generates `Resize` to 40–161 columns × 10–51
rows at elevated weight while overlays are open):

```bash
# from a checkout of the a1s repository
npm ci
go build ./...

A1S_BOMBADIL_SWARM_PROFILE=resize-overlay \
A1S_BOMBADIL_SWARM_SEED=1 \
BOMBADIL_TIME_LIMIT=60s \
BOMBADIL_OUTPUT_PATH=/tmp/bombadil-resize-race \
bash tests/bombadil/run-sdk-mock.sh
```

The failure is intermittent (a capture race), so loop a handful of seeds if
the first run passes:

```bash
for s in 1 2 3 4 5 6 7 8; do
  A1S_BOMBADIL_SWARM_PROFILE=resize-overlay A1S_BOMBADIL_SWARM_SEED=$s \
  BOMBADIL_TIME_LIMIT=60s BOMBADIL_OUTPUT_PATH=/tmp/resize-race-$s \
  bash tests/bombadil/run-sdk-mock.sh || echo "seed $s violated"
done
```

Then inspect the trace for damaged frames following `Resize` actions:

```bash
grep -n '"violations":\[{' /tmp/bombadil-resize-race/trace.jsonl
grep -c $'�' /tmp/bombadil-resize-race/trace.jsonl   # U+FFFD count
```

In every violation we triaged, the snapshot's `lastAction` is `Resize` (or
the frame is within the first repaint after one) and the extracted rows show
the signature above.

## Expected behavior

A frame snapshot handed to extractors after a `Resize` action reflects a
complete post-repaint frame: runes decoded whole (no U+FFFD from split UTF-8
sequences), no rows or line tails from the pre-resize frame, no duplicated
rows the app never drew.

## Actual behavior

Post-Resize snapshots intermittently interleave pre- and post-resize content
and split multi-byte runes at capture read boundaries, producing frames the
app never emitted; spec properties evaluated over those frames report false
violations.

## Suspected cause / fix direction

The capture layer appears to read and decode the PTY stream in chunks that
are not rune-aligned and not synchronized with the repaint triggered by the
resize. Re-synchronizing the capture after a `Resize` (snapshot only complete
frames) and decoding UTF-8 rune-safely across read boundaries before grid
parsing would remove the whole class.

## Environment

- Bombadil: source-built from <FILL IN: commit/tag>, `terminal test
  --specification` (experimental terminal support)
- App under test: a1s (Go / Bubble Tea v2 TUI); every frame line ends with
  `ESC[K`
- OS: Linux x86_64 (also reproduced under WSL2)

## Our current workaround

The a1s harness gates resize out of swarm batches: `A1S_BOMBADIL_NO_RESIZE=1`
removes `Resize` from the generated action set (and the swarm CI workflow
pins it) until the capture race is fixed. Resize-enabled runs are otherwise
dominated by emulator tearing rather than new signal.
