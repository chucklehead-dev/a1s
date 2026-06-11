// Swarm action subsets (Groce et al., ISSTA 2012): each run enables a random
// SUBSET of the action groups instead of the full table, because an
// always-available action can SUPPRESS bugs everywhere else (e.g. "r"
// refresh bumps the browse generation and masks stale-result bugs; esc
// collapses modal stacks and masks deep-stack bugs). This module is pure —
// no Bombadil imports, no environment reads — so the vector is a function of
// the seed alone and any consumer (the run script, a future
// trigger/suppressor miner) can re-derive a run's configuration.

export type SwarmActionVector = {
  resizeTerminal: boolean;
  genericNavigation: boolean;
  browserReadOnlyActions: boolean;
  overlayActions: boolean;
  pickerInput: boolean;
  writeCancelEntrypoints: boolean;
};

// mulberry32: a tiny deterministic PRNG so the drawn vector depends only on
// the seed, never on Math.random or call order elsewhere.
function mulberry32(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// rollActionVector draws each group independently at ~50% (the swarm-testing
// default), then applies the hard constraints: resize honors the harness
// gate, and at least one group must be able to drive the app or the run
// idles forever and explores nothing.
export function rollActionVector(
  seed: number,
  noResize: boolean,
): SwarmActionVector {
  const rand = mulberry32(seed);
  const flip = () => rand() < 0.5;
  const vector: SwarmActionVector = {
    resizeTerminal: flip(),
    genericNavigation: flip(),
    browserReadOnlyActions: flip(),
    overlayActions: flip(),
    pickerInput: flip(),
    writeCancelEntrypoints: flip(),
  };
  if (noResize) vector.resizeTerminal = false;
  if (
    !vector.genericNavigation &&
    !vector.browserReadOnlyActions &&
    !vector.overlayActions &&
    !vector.pickerInput
  ) {
    vector.genericNavigation = true;
  }
  return vector;
}
