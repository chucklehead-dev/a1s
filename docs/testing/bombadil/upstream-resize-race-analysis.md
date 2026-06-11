# Bombadil resize capture race — root-cause analysis appendix

Companion to [upstream-resize-race.md](upstream-resize-race.md) (the
paste-ready issue draft). This file is the full evidence log: source
archaeology, the dynamic repro runs, and how each artifact in the damage
signature maps to a line of Bombadil code. Internal — not part of the issue
text itself.

## Code examined

- Bombadil: `github.com/antithesishq/bombadil`, Rust workspace.
  - Current HEAD analyzed: `5501eb07870117223d5a6ac673c8361c090b8062`
    (2026-06-10, "Use antithesis SDK for RNG (#202)").
  - Vintage matching our pinned test binary (`~/.local/bin/bombadil`,
    0.5.0, built 2026-06-04): `c3b96fa` (2026-06-02, "Log chosen action,
    not last action (#186)").
- Terminal emulation: `libghostty-rs` rev `455c3420` wrapping Ghostty
  `b869a6e5` (`src/terminal/stream.zig`, `UTF8Decoder.zig`,
  `Terminal.zig`).
- The capture pipeline lives in `lib/bombadil-terminal/src/{pty,driver}.rs`:
  a dedicated thread reads the PTY master in 1024-byte chunks into a
  bounded channel; the driver drains the channel into
  `libghostty-vt`'s `vt_write`, then snapshots the emulator grid
  (`extract_state`) and hands it to the JS extractors and the LTL verifier.

## Finding 1 — per-chunk lossy UTF-8 decode (our binary's bug, fixed upstream 2026-06-09)

At `c3b96fa` the PTY reader thread decoded **each 1024-byte `read()`
chunk independently**:

```rust
// lib/bombadil-terminal/src/pty.rs:51-58 @ c3b96fa
let mut buffer = [0u8; 1024];
...
let chunk = String::from_utf8_lossy(&buffer[..n]).into();
```

A multi-byte rune split across a `read()` boundary is ill-formed on both
sides, so `from_utf8_lossy` substitutes U+FFFD on each side — the bytes
are then *printed as replacement characters into the emulator grid*.

The crucial second-order effect: **one split rune becomes two (or three)
U+FFFD cells**. A truncated `E2 94` tail is one maximal subpart → one
U+FFFD; the orphan `80` (or `94 80`) head of the next chunk is one or two
more. The application emitted exactly `columns` runes for a border row,
but the capture now renders `columns + 1` (or `+2`) cells → the row
**overflows and soft-wraps** → every row below it shears down by one →
"bottom-right corner on a line of its own", duplicated table rows, two
`>` cursor rows at once. The entire stale-tail half of the damage
signature is a *consequence* of the U+FFFD inflation, not a separate
emulator bug.

Resize correlation: a 1 KiB boundary only falls mid-rune when the app
emits ≥ 1 KiB bursts, and a boundary landing inside a box-drawing border
run (3 bytes/rune) splits a rune with probability 2/3. Steady-state a1s
repaints are small diffs; `Resize` triggers full-screen Bubble Tea
repaints (tens of KiB), so practically every resize storm produces split
runes. (The same holds for the initial startup paint — see the one
startup-onset outlier below.)

Fixed upstream (incidentally) by `9848737` "Terminal: represent a grid of
cells with styles (#190)", 2026-06-09: the channel now carries raw
`Bytes` (`pty.rs:42,56` @ HEAD) and the bytes go straight into
`ghostty_terminal_vt_write`, whose persistent `Stream` keeps UTF-8
decoder state **across** calls (Ghostty `src/terminal/c/terminal.zig:33-37,291-297`;
`stream.zig:505-509` resumes a partial sequence, scalar tail at
`stream.zig:539-543`; `UTF8Decoder.zig` is a streaming DFA).

### Dynamic confirmation (our pinned binary, 2026-06-04 build)

`resize-overlay` profile, 45 s per seed, hermetic SDK-mock world:

```
for s in 1 2 3; do
  A1S_BOMBADIL_SWARM_PROFILE=resize-overlay A1S_BOMBADIL_SWARM_SEED=$s \
  BOMBADIL_TIME_LIMIT=45s BOMBADIL_OUTPUT_PATH=/tmp/rr-old-$s \
  BOMBADIL_BIN=$HOME/.local/bin/bombadil bash tests/bombadil/run-sdk-mock.sh
done
```

| seed | frames | Resize actions | trace lines w/ U+FFFD | damage onsets | onsets ≤6 actions after a Resize |
|-----:|-------:|---------------:|----------------------:|--------------:|---------------------------------:|
| 1    | 1890   | 140            | 837                   | 45            | 45/45 |
| 2    | 765    | 57             | 315                   | 18            | 17/18 (outlier: startup paint, frame 1) |
| 3    | 715    | 49             | 434                   | 18            | 17/18 (outlier: Resize 7 actions back) |

Sampled damaged rows show the predicted split-border signature — a row of
`─` ending in replacement chars with the orphan continuation rendered at
the start of the overflowed next line:

```
┌─────────────────────────────────────────────────────────────────────────────��
�─
```

All three runs exited 0 — the damage is present in hundreds of captured
frames whether or not a property happens to fire on one of them.

## Finding 2 — drain deadline drops a consumed chunk (regression at current HEAD)

`1dfddb5` "Add timeout for terminal programs that output forever (#201)",
2026-06-09, rewrote the drain loop with the deadline test placed *after*
the channel read in a let-chain:

```rust
// lib/bombadil-terminal/src/driver.rs:92-99 @ 5501eb0
fn drain_output(&mut self, timeout: Duration) {
    let deadline = Instant::now() + timeout;
    while let ReadResult::Chunk(data) = self.output.try_read()
        && Instant::now() < deadline
    {
        self.terminal.vt_write(&data);
    }
}
```

Let-chains evaluate left to right: `try_read()` consumes the chunk from
the channel first; if the deadline check then fails, the loop body never
runs and `data` is **dropped without reaching `vt_write`** — up to 1 KiB
of VT stream silently lost. A standalone test of the exact control-flow
shape confirms the semantics (20 queued chunks totalling 50 bytes,
deadline already expired): `written=0 remaining_in_channel=48 lost=2` —
the consumed chunk is gone.

The deadline (`quiescence_timeout`, hard-coded 100 ms at
`lib/bombadil-cli/src/terminal.rs:112`) is only reachable when the app
produces output continuously for >100 ms — i.e. precisely during resize
storms, when full-screen repaints stack up while the (boa-interpreted) JS
extractors run between frames and the 64×1 KiB channel + 64 KiB kernel
PTY buffer back-fill. When it fires it recreates the same damage class as
Finding 1, but worse:

- the dropped chunk's edges split runes → orphan continuation bytes →
  Ghostty's error-replacing decoder emits U+FFFD (`UTF8Decoder.zig:75-80`);
- the dropped chunk's *contents* (cursor addressing, `ESC[K`, row text)
  vanish → rows that were repainted in that fragment keep their stale
  pre-resize content **permanently**, because a diff-based renderer
  (Bubble Tea) never rewrites cells it believes are already correct.

So upgrading past #190 does not retire the issue: the U+FFFD-inflation
shear is gone, but burst-conditioned byte loss reintroduces both U+FFFD
and stale rows, now unhealable. The candidate patch in the issue draft
fixes this by writing the consumed chunk before honoring the deadline.

## Finding 3 — no settle window after Resize; emulator resized ahead of in-flight output (all versions)

Two cooperating sequencing gaps, both still present at HEAD:

- `apply(Resize)` resizes the **emulator first**, the PTY second
  (`driver.rs:217-221` @ 5501eb0), and drains nothing beforehand. Output
  the app generated for the old size — still in the channel, the kernel
  PTY buffer, or the app's stdout buffer — is then interpreted on the
  new grid: a 161-column row printed into a 120-column grid soft-wraps
  (duplicated rows, border corner on its own line); Ghostty additionally
  reflows the primary screen on resize (`Terminal.zig:2882-2911`).
- The first `next_event` after the Resize snapshots immediately: at HEAD
  the `Empty` arm does nothing (`driver.rs:183-191`) — there is **no
  wait whatsoever** for the SIGWINCH-triggered repaint, which takes
  milliseconds to even begin. (Pre-#190 there was at least a 1 ms idle
  window, `QUIESCENCE_IDLE` @ c3b96fa `driver.rs:23,179`; #190 removed
  it. The 100 ms `quiescence_timeout` of #201 is a *cap* on drain time,
  not a settle wait — the drain still exits on the first empty poll.)

These produce *transient* torn frames (they heal once the repaint is
drained) — the app-side `frameSettled()` guards absorb most of them, but
they parse as frames the app never emitted whenever the reflowed content
happens to look structurally complete.

## Experiment matrix

| build | decode path | drain | result |
|-------|-------------|-------|--------|
| pinned binary (2026-06-04, ≈c3b96fa) | per-chunk `from_utf8_lossy` | unbounded, 1 ms idle settle | U+FFFD + shear reproduce on every seed (table above) |
| HEAD 5501eb0 (instrumented), 100 ms deadline | raw `Bytes` → stateful ghostty stream | drop-on-deadline (latent) | clean in 20 s runs on this machine; deadline never expired |
| HEAD shipped loop, 2 ms deadline (fault injection) | same | drop-on-deadline | 222 drops → U+FFFD + fabricated `└` + 3 false violations |
| HEAD patched loop, 2 ms deadline | same | bounded, never drops | 617 deadline expiries, zero loss, zero damage |

Instrumentation on the HEAD build: (a) log + count any chunk consumed
after the deadline (the would-be drop), (b) scan every captured grid for
U+FFFD cells and log them with `last_action`.

### HEAD as shipped (100 ms deadline) — defect 1 fix verified, defect 2 latent here

Self-contained workload, no a1s needed: a "painter" that repaints a full
screen of `─` runes forever (the exact "program that outputs forever" #201
targets), and a spec generating Resize at high weight with one property —
`always(replacementCells.current === 0)`. The app emits only U+2500, so
any U+FFFD in a capture is manufactured by the capture layer.

| run | producer | frames | resizes | drops logged | U+FFFD (trace) | violations |
|---|---|---:|---:|---:|---:|---:|
| painter, 20 s | python3, ~12 KiB/frame | 1479 | 788 | 0 | 0 | 0 |
| flood, 20 s | `yes` with a 1000-rune `─` line | — | — | 0 | 0 | 0 |

Two conclusions: (a) the same workload that saturates a pre-#190 build
with U+FFFD is **clean at HEAD** — #190's stateful decode fix is
effective; (b) the #201 chunk drop did **not** fire naturally on this
machine: `vt_write` + `try_recv` consume faster than the reader thread's
1 KiB-per-syscall production, so the channel goes momentarily empty
before 100 ms of continuous drain ever elapses. The drop is
**latent** — it needs the consumer to fall behind for a full deadline
window (slower hardware, CI contention, larger grids, scrollback-heavy
streams).

### Fault injection — the drop mechanism demonstrated end-to-end

The deadline is hard-coded (`lib/bombadil-cli/src/terminal.rs:112`), so
the trigger condition was injected by shrinking it from 100 ms to 2 ms and
A/B-testing the shipped loop against the candidate patch under identical
pressure:

| build (all @2 ms deadline) | workload | deadline expiries | bytes lost | U+FFFD frames | fabricated glyphs | violations | exit |
|---|---|---:|---:|---:|---:|---:|---:|
| shipped loop | `yes` flood, 20 s, 400 resizes, 789 frames | 222 | 222 chunks (~1 KiB each) | 3 | 2 lines | 3 | 1 |
| shipped loop | a1s, 30 s, 1070 resizes, 2151 frames | 4 | 4 chunks | 0* | — | 0 | 0 |
| patched loop | `yes` flood, 20 s, 949 frames | 617 | **0** | **0** | **0** | **0** | 0 |
| patched loop | a1s, 30 s, 1185 resizes, 2402 frames | 1 | **0** | **0** | **0** | **0** | 0 |

\* bytes verifiably lost from the app's stream (the instrumentation logged
each dropped chunk — one ended mid-`ESC[K`, two began with orphan `0x80`
continuation bytes); damage cells were repainted before a snapshot caught
them in this run. Loss without a visible marker is the *worst* case: the
capture is wrong with no tell-tale.

The drop boundaries logged by the instrumentation match the predicted
shape exactly — e.g. `DROPPING 1024 bytes (first=Some(e2) last=Some(e2))`
(chunk ends on a truncated lead byte) followed by the next drop's
`first=Some(80)` (orphan continuation).

**Fabricated valid glyphs.** One damaged frame in the shipped-loop flood
run contained `└` (U+2514, `E2 94 94`) — a glyph the program *never
emitted* (it prints only `─`, `E2 94 80`). The dropped chunk spliced the
lead bytes `E2 94` of one rune onto the continuation byte `94` of
another, fabricating a different valid character with **no U+FFFD
marker**. Byte loss does not merely produce replacement characters; it
can silently rewrite content. (A 1024-byte drop shifts a 3-byte-rune run
by 1024 ≡ 1 (mod 3), so the seam is always mid-rune inside a border row.)

The patched loop hits the deadline *more often* (617 vs 222 — it spends
its budget writing instead of returning early) yet loses nothing: the
deadline still bounds each drain pass (#201's intent), and the deferred
backlog is picked up by the next `next_event`.

### Self-contained repro artifacts (no a1s required)

`paint.py` — full-screen `─` painter tracking SIGWINCH (or just
`yes "$(python3 -c 'print("─"*1000)')"` as the flood producer):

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

`spec.ts` — Resize-heavy actions plus the capture-integrity property:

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

Run: `bombadil terminal test --specification ./spec.ts --time-limit 20s
--output-path /tmp/out -- python3 paint.py` (the app emits only U+2500,
so any U+FFFD or `└` in `/tmp/out/trace.jsonl` is capture damage).

## How each signature artifact maps to a cause

| artifact in a1s traces | mechanism |
|---|---|
| U+FFFD mid-border | split 3-byte rune at a 1 KiB chunk boundary: per-chunk lossy decode (Finding 1) or chunk drop (Finding 2) |
| border corner wrapped onto its own line | row inflated by U+FFFD substitution (1 rune → 2-3 cells) overflows and wraps (F1); or old-width row printed into narrower resized grid (F3) |
| duplicated table rows / two `>` cursor rows | vertical shear below an overflowed row (F1); reflow/wrap of in-flight pre-resize output (F3) |
| stale row tails that never heal | repaint fragment lost in a dropped chunk; diff renderer never redraws those cells (F2) |
| "every violating frame follows a Resize" | resize → full-screen repaint → the only sustained ≥1 KiB bursts in the run |

## Repro environment

- Linux x86_64 (WSL2), a1s worktree @ 5e59d0f, hermetic SDK-mock world
  (no AWS credentials), `tests/bombadil/run-sdk-mock.sh`,
  `resize-overlay` profile (Resize weight 18, 40-161 cols × 10-51 rows).
- Pinned binary: `bombadil 0.5.0`, source-built 2026-06-04.
- Source builds: cargo 1.95.0 + Zig 0.15.2 (Ghostty `requireZig` rejects
  0.16; the snap's disabled `15308` revision provides 0.15.2 —
  `ln -s /snap/zig/15308/zig` into a PATH shim).
