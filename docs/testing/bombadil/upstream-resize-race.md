# DRAFT — upstream issue for github.com/antithesishq/bombadil

Status: ready to file, NOT yet posted. This is a draft for the maintainer to
review and submit; nothing here has been sent upstream. Root cause has been
diagnosed in the Bombadil source (commit `5501eb0`) and dynamically confirmed
against our pinned binary — see the Root cause section and the full evidence
log in [upstream-resize-race-analysis.md](upstream-resize-race-analysis.md).

---

## Title

`terminal test`: post-Resize frame captures contain U+FFFD-damaged runes and
stale/duplicated row tails the app never emitted

## Summary

With the experimental terminal emulation (`bombadil terminal test
--specification …`), frames captured immediately after a generated `Resize`
action intermittently contain content the application under test never wrote:

- U+FFFD replacement characters in the middle of box-drawing borders —
  multi-byte UTF-8 runes split across PTY read boundaries and decoded
  independently;
- stale line tails from the pre-resize frame glued onto repainted rows, and
  whole duplicated table rows in the parsed grid;
- the bottom-right border corner wrapped onto a line of its own, and two `>`
  cursor rows visible at once.

Extractors then parse the damaged frame and `always`-properties fire false
violations. The violating frames in our traces ALWAYS follow a `Resize`
action and always show the same damage signature.

We have traced this to three distinct defects in the capture pipeline (one
already fixed on main, one a fresh regression on main, one present in every
version); details and a candidate patch below.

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
- Confirmed: with our pinned Bombadil build, three 45-second `resize`-heavy
  runs produced 837/315/434 trace lines containing U+FFFD (the app emits
  none), with 79 of 81 distinct damage onsets within six actions of a
  `Resize` — and **all three runs exited 0**, i.e. the corruption exists
  independently of whether a property happens to fire on a damaged frame.

## Root cause

Analyzed at `5501eb0` ("Use antithesis SDK for RNG (#202)", 2026-06-10) and
at `c3b96fa` (2026-06-02, the vintage of the binary our reports came from).
The capture path is: a reader thread reads the PTY master in 1024-byte
chunks into a bounded channel (`lib/bombadil-terminal/src/pty.rs:51-58`);
the driver drains the channel into `libghostty-vt`'s `vt_write`, then
snapshots the emulator grid (`lib/bombadil-terminal/src/driver.rs`,
`extract_state`).

### 1. Per-chunk lossy UTF-8 decode (releases before 2026-06-09; confirmed dynamically)

At `c3b96fa`, `lib/bombadil-terminal/src/pty.rs:57` decoded each 1024-byte
read independently:

```rust
let chunk = String::from_utf8_lossy(&buffer[..n]).into();
```

A multi-byte rune split across a `read()` boundary decodes to U+FFFD on
both sides. Worse, one split 3-byte rune becomes **two or three** U+FFFD
cells, so a full-width border row gains extra cells, overflows the line,
and soft-wraps — shearing every row below it. That single defect produces
the *entire* signature: U+FFFD mid-border, the corner on its own line,
duplicated rows, two cursor rows. The Resize correlation is throughput:
only full-screen repaints (resize storms, startup) emit the ≥1 KiB bursts
that make a chunk boundary land mid-rune (p = 2/3 inside a box-drawing
run).

This was fixed — apparently incidentally — by `9848737` ("Terminal:
represent a grid of cells with styles (#190)"): the channel now carries raw
`Bytes` into `ghostty_terminal_vt_write`, whose persistent stream keeps
UTF-8 decode state across calls (Ghostty `stream.zig:505-543`,
`UTF8Decoder.zig`).

### 2. Drain deadline silently drops a consumed chunk (regression on current main)

`1dfddb5` ("Add timeout for terminal programs that output forever (#201)")
introduced `drain_output` with the deadline test placed after the channel
read inside the let-chain (`lib/bombadil-terminal/src/driver.rs:92-99` @
`5501eb0`):

```rust
fn drain_output(&mut self, timeout: Duration) {
    let deadline = Instant::now() + timeout;
    while let ReadResult::Chunk(data) = self.output.try_read()
        && Instant::now() < deadline
    {
        self.terminal.vt_write(&data);
    }
}
```

Let-chains evaluate left to right: `try_read()` consumes a chunk from the
channel; if the deadline check then fails, the loop body is skipped and the
chunk is **dropped without reaching `vt_write`** — up to 1 KiB of VT stream
silently lost. The 100 ms deadline (`lib/bombadil-cli/src/terminal.rs:112`)
is reachable exactly during sustained bursts — resize storms, or any
program that outputs continuously — and a dropped chunk reintroduces the
same damage class as defect 1, but unhealable:

- split runes at the drop edges → orphan continuation bytes → Ghostty's
  error-replacing decoder emits U+FFFD (`UTF8Decoder.zig:75-80`);
- the seam can also **fabricate valid glyphs the app never emitted** (we
  captured `└` from a program that only ever prints `─`: the drop spliced
  `E2 94` from one rune onto the `94` of another) — corruption with no
  replacement-character tell-tale;
- the dropped repaint fragment (cursor addressing, `ESC[K`, row content)
  is gone, so stale pre-resize rows persist **forever** — a diff-based
  renderer like Bubble Tea never rewrites cells it believes are correct.

Confirmed end-to-end by fault injection (instrumented builds at
`5501eb0`, deadline shrunk 100 ms → 2 ms to make expiry reliable on a fast
machine; the loss mechanism itself is unconditional once the deadline
expires mid-burst). Identical 20 s flood workload, Resize-heavy spec, app
prints only U+2500:

| drain loop | deadline expiries | chunks dropped | U+FFFD frames | fabricated glyphs | property violations |
|---|---:|---:|---:|---:|---:|
| shipped (`5501eb0`) | 222 | 222 | 3 | 2 | 3 (exit 1) |
| patched (Appendix A) | 617 | **0** | **0** | **0** | **0** (exit 0) |

At the shipped 100 ms deadline the drop did not fire on our (fast,
unloaded) machine in 20 s runs — `vt_write` outpaces the reader thread's
1 KiB-per-syscall production, so the channel empties before 100 ms of
continuous drain elapses. The defect is latent: it needs the consumer to
fall behind for a full window (CI contention, slower hardware, larger
grids, scrollback-heavy streams). Candidate patch in Appendix A;
self-contained repro (no a1s needed) in Appendix B.

### 3. No settle window after Resize; emulator resized ahead of in-flight output (all versions)

`apply(Resize)` resizes the emulator grid first and the PTY second, draining
nothing beforehand (`driver.rs:217-221` @ `5501eb0`). Output the app
generated for the old size — still in the channel or kernel PTY buffer —
is then interpreted on the new grid: an old-width row soft-wraps on a
narrower grid (duplicated rows, corner on its own line), and Ghostty
additionally reflows the primary screen (`Terminal.zig:2882-2911`).
Meanwhile the first `next_event` after the Resize snapshots immediately:
the `Empty` arm does nothing (`driver.rs:183-191`), so there is no wait at
all for the SIGWINCH-triggered repaint. (Before #190 there was at least a
1 ms idle window — `QUIESCENCE_IDLE`, `driver.rs:23` @ `c3b96fa`; #190
removed it, and #201's `quiescence_timeout` is a cap on drain time, not a
settle wait — the drain still exits on the first empty poll.)

These frames are transient (they heal once the repaint is drained), but
they are still frames the app never emitted, handed to extractors.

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

Then inspect the trace for damaged frames following `Resize` actions:

```bash
grep -n '"violations":\[{' /tmp/bombadil-resize-race/trace.jsonl
grep -c $'�' /tmp/bombadil-resize-race/trace.jsonl   # U+FFFD count
```

With a pre-#190 build this reproduces on effectively every seed (hundreds
of damaged frames per 45 s run); a violation additionally requires a
property to evaluate one of the damaged frames, so prefer the U+FFFD count
as the oracle. On current main, defect 1 is fixed and the remaining damage
(defects 2 and 3) is burst- and timing-dependent — loop seeds and look for
U+FFFD (defect 2) and transient post-Resize row shear (defect 3).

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

## Suggested fixes

1. (Shipped) #190 already fixed the per-chunk lossy decode by feeding raw
   bytes to Ghostty's stateful stream decoder.
2. Never drop a consumed chunk in `drain_output` — move the deadline test
   after `vt_write` (Appendix A). One-line restructure, no behavior change
   other than not losing data.
3. Drain pending output *before* resizing the emulator in
   `apply(Resize)`, so in-flight bytes are interpreted at the size they
   were produced for; and reinstate a real settle wait (e.g.
   `recv_timeout` with a short idle window, bounded by the existing
   100 ms cap) before `extract_state`, so the first post-Resize snapshot
   is taken after the SIGWINCH repaint rather than before it.

## Environment

- Bombadil: analyzed at `5501eb07870117223d5a6ac673c8361c090b8062`
  (2026-06-10); damage confirmed dynamically with a 0.5.0 source build of
  2026-06-04 (pre-#190, i.e. defect 1 present), `terminal test
  --specification` (experimental terminal support)
- Terminal emulation: libghostty-rs `455c3420` / Ghostty `b869a6e5`
- App under test: a1s (Go / Bubble Tea v2 TUI); every frame line ends with
  `ESC[K`
- OS: Linux x86_64 (also reproduced under WSL2)

## Our current workaround

The a1s harness gates resize out of swarm batches: `A1S_BOMBADIL_NO_RESIZE=1`
removes `Resize` from the generated action set (and the swarm CI workflow
pins it) until the capture race is fixed. Resize-enabled runs are otherwise
dominated by emulator tearing rather than new signal.

## Appendix A — candidate patch (defect 2, against `5501eb0`)

```diff
diff --git a/lib/bombadil-terminal/src/driver.rs b/lib/bombadil-terminal/src/driver.rs
--- a/lib/bombadil-terminal/src/driver.rs
+++ b/lib/bombadil-terminal/src/driver.rs
@@ -91,10 +91,11 @@ impl TerminalDriver {
     #[hotpath::measure]
     fn drain_output(&mut self, timeout: Duration) {
         let deadline = Instant::now() + timeout;
-        while let ReadResult::Chunk(data) = self.output.try_read()
-            && Instant::now() < deadline
-        {
+        while let ReadResult::Chunk(data) = self.output.try_read() {
             self.terminal.vt_write(&data);
+            if Instant::now() >= deadline {
+                break;
+            }
         }
     }
```

Rationale: let-chains evaluate left to right, so the original code consumes
a chunk from the reader channel and then drops it whenever the deadline
check fails — silently losing up to 1 KiB of the application's VT stream.
Writing the consumed chunk before honoring the deadline preserves the
intent of #201 (bound the time spent draining a program that outputs
forever) without ever discarding data: the bytes that were already taken
out of the channel always reach the emulator, and the remaining backlog is
picked up by the next `next_event`. Verified A/B under fault injection
(2 ms deadline, identical flood + Resize workload): shipped loop 222
dropped chunks / 3 U+FFFD frames / 3 false violations; patched loop 617
deadline expiries, zero loss, zero damage.

## Appendix B — self-contained repro (no a1s checkout needed)

The system under test prints nothing but U+2500 (`─`), so **any** U+FFFD —
or any other glyph — in a captured frame was manufactured by the capture
layer.

`paint.py`:

```python
import os, signal, sys

size = {"cols": 100, "rows": 40}

def update_size(*_):
    try:
        ts = os.get_terminal_size(sys.stdout.fileno())
        size["cols"], size["rows"] = ts.columns, ts.lines
    except OSError:
        pass

signal.signal(signal.SIGWINCH, update_size)
update_size()
out = sys.stdout
while True:
    try:
        out.write("\x1b[H")
        for _ in range(size["rows"] - 1):
            out.write("─" * size["cols"] + "\x1b[K\n")
        out.flush()
    except InterruptedError:
        continue
    except BrokenPipeError:
        break
```

`spec.ts`:

```ts
import { always } from "@antithesishq/bombadil";
import { integers } from "@antithesishq/bombadil/random";
import { actions, extract } from "@antithesishq/bombadil/terminal";

const replacementCells = extract((state) => {
  let count = 0;
  for (let index = 0; index < state.grid.size.rows; index++) {
    const text = state.grid.rowText(index);
    for (const ch of text) {
      if (ch === "�") count++;
    }
  }
  return count;
});

export const resizeHeavy = actions(() => [
  {
    Resize: {
      size: {
        columns: integers().min(40).max(161).generate(),
        rows: integers().min(10).max(51).generate(),
      },
    },
  },
  { TypeText: { text: "" } },
]);

export const noManufacturedReplacementChars = always(
  () => replacementCells.current === 0,
);
```

Run:

```bash
bombadil terminal test --specification ./spec.ts --time-limit 20s \
  --output-path /tmp/bombadil-repro -- python3 paint.py
grep -c $'�' /tmp/bombadil-repro/trace.jsonl
```

- Against a pre-#190 build this reports U+FFFD frames immediately
  (defect 1; the spec API there predates the styled grid — read the rows
  via `state.rows` instead of `state.grid.rowText(i)`). For maximum
  pressure replace the painter with `yes "$(python3 -c 'print("─"*1000)')"`.
- Against current main, defect 2 additionally requires the drain deadline
  to expire mid-burst, which depends on machine load; shrinking the
  hard-coded `Duration::from_millis(100)` at
  `lib/bombadil-cli/src/terminal.rs:112` (e.g. to 2 ms) makes it fire
  deterministically and the property report the manufactured U+FFFD.
