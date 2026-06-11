import { from, integers } from "@antithesishq/bombadil";
import {
  actions,
  weighted,
  type Action,
} from "@antithesishq/bombadil/terminal";

import { surface } from "./extractors.ts";
import { currentRunConfig } from "./runconfig.ts";
import { rollActionVector, type SwarmActionVector } from "./swarm.ts";

const KEY = {
  esc: "\x1b",
  enter: "\r",
  tab: "\x09",
  ctrlSpace: "\x00",
  ctrlBackslash: "\x1c",
  backspace: "\x7f",
  delete: "\x1b[3~",
  up: "\x1b[A",
  down: "\x1b[B",
  pageUp: "\x1b[5~",
  pageDown: "\x1b[6~",
};

const TYPE_FRAGMENTS = [
  "credentials",
  "creds",
  "scope",
  "aliases",
  "alias",
  "sso",
  "ec2",
  "iam",
  "s3",
  "bucket",
  "instance",
  "role",
  "policy",
  "log",
];

declare const process: { env: Record<string, string | undefined> };

function typeText(text: string): Action {
  return { TypeText: { text } };
}

function resize(columns: number, rows: number): Action {
  return { Resize: { size: { columns, rows } } };
}

function oneOf<T>(items: T[]): T {
  return from(items).generate();
}

function hasRows(): boolean {
  return surface.current.list.identifiers.length > 0;
}

function isBrowser(): boolean {
  return (
    surface.current.screen === "resource-list" ||
    surface.current.screen === "resource-detail"
  );
}

function swarmProfile(): string {
  if (typeof process === "undefined") return "list-basic";
  return process.env.A1S_BOMBADIL_SWARM_PROFILE ?? "list-basic";
}

// Bombadil's experimental terminal emulation reflows imperfectly on resize:
// repainted frames can keep stale line tails and multibyte-rune damage
// (U+FFFD) that the app itself never emitted (every app frame line ends with
// ESC[K — see cmd/a1s TestFrameClearsTerminalLineSuffixesAfterRootJoin).
// Those artifacts leak into extraction and fire properties falsely, on any
// binary. A1S_BOMBADIL_NO_RESIZE=1 removes resize actions so swarm runs can
// gate refactors deterministically until the emulator hardens.
function resizeDisabled(): boolean {
  if (typeof process === "undefined") return false;
  return process.env.A1S_BOMBADIL_NO_RESIZE === "1";
}

// ---- swarm action subsets ----------------------------------------------
//
// With the injected "swarm" profile each run enables a random SUBSET of the
// action groups — swarm testing (Groce et al., ISSTA 2012): an
// always-available action can SUPPRESS bugs everywhere else (e.g. "r"
// refresh bumps the browse generation and masks stale-result bugs; esc
// collapses modal stacks and masks deep-stack bugs). The sandbox cannot
// read env vars (see runconfig.ts), so run-sdk-mock.sh injects the profile
// and action seed via a generated wrapper spec, and each group's callback
// gates LAZILY — after the wrapper body has run — by returning [], the same
// no-op contract the groups already use for off-screen states. The vector
// is a pure function of the action seed (swarm.ts), so a violation's
// configuration is re-derivable for trigger/suppressor mining.

let cachedSwarmVector: SwarmActionVector | null = null;

function swarmGroupEnabled(group: keyof SwarmActionVector): boolean {
  const cfg = currentRunConfig();
  if (cfg.profile !== "swarm") return true;
  if (!cachedSwarmVector) {
    cachedSwarmVector = rollActionVector(
      cfg.actionSeed,
      cfg.noResize || resizeDisabled(),
    );
  }
  return cachedSwarmVector[group];
}

export const idle = actions((): Action[] => [typeText("")]);

export const resizeTerminal = actions((): Action[] => {
  if (!swarmGroupEnabled("resizeTerminal")) return [];
  return [
    resize(
      integers().min(40).max(161).generate(),
      integers().min(10).max(51).generate(),
    ),
  ];
});

export const genericNavigation = actions((): Action[] => {
  if (!swarmGroupEnabled("genericNavigation")) return [];
  const current = surface.current;
  const out: Action[] = [
    typeText(KEY.up),
    typeText(KEY.down),
    typeText("j"),
    typeText("k"),
    typeText("?"),
    typeText(""),
  ];

  if (current.screen !== "startup") out.push(typeText(KEY.esc));
  if (current.screen === "resource-detail") {
    out.push(typeText(KEY.pageUp), typeText(KEY.pageDown));
    out.push({ ScrollUp: {} }, { ScrollDown: {} });
  }
  return out;
});

export const pickerInput = actions((): Action[] => {
  if (!swarmGroupEnabled("pickerInput")) return [];
  const current = surface.current;
  if (current.screen !== "resource-type") {
    return [];
  }

  return [
    typeText("/"),
    typeText(oneOf(TYPE_FRAGMENTS)),
    typeText(KEY.backspace),
    typeText(KEY.up),
    typeText(KEY.down),
    typeText(KEY.enter),
    typeText(KEY.esc),
  ];
});

export const livePickerInput = actions((): Action[] => {
  const current = surface.current;
  if (current.screen !== "resource-type") {
    return [];
  }

  return [
    typeText("/"),
    typeText(oneOf(TYPE_FRAGMENTS)),
    typeText(KEY.backspace),
    typeText(KEY.up),
    typeText(KEY.down),
    typeText(KEY.enter),
    typeText(KEY.esc),
  ];
});

export const browserReadOnlyActions = actions((): Action[] => {
  if (!swarmGroupEnabled("browserReadOnlyActions")) return [];
  const current = surface.current;
  if (current.overlay !== "none") return [];

  switch (current.screen) {
    case "resource-list": {
      const out: Action[] = [
        typeText("r"),
        typeText(":"),
        typeText("c"),
        typeText("P"),
        typeText("S"),
        typeText("E"),
        typeText(KEY.up),
        typeText(KEY.down),
      ];
      if (hasRows()) out.push(typeText(KEY.enter), typeText(" "));
      return out;
    }
    case "resource-detail":
      return [
        typeText("r"),
        typeText(":"),
        typeText("S"),
        typeText(KEY.esc),
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.pageUp),
        typeText(KEY.pageDown),
      ];
    default:
      return [];
  }
});

export const liveBrowserReadOnlyActions = actions((): Action[] => {
  const current = surface.current;
  if (current.overlay !== "none") return [];

  switch (current.screen) {
    case "resource-list": {
      const out: Action[] = [
        typeText("r"),
        typeText(":"),
        typeText("c"),
        typeText("P"),
        typeText("S"),
        typeText(KEY.up),
        typeText(KEY.down),
      ];
      if (hasRows()) out.push(typeText(KEY.enter), typeText(" "));
      return out;
    }
    case "resource-detail":
      return [
        typeText("r"),
        typeText(":"),
        typeText(KEY.esc),
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.pageUp),
        typeText(KEY.pageDown),
      ];
    default:
      return [];
  }
});

export const overlayActions = actions((): Action[] => {
  if (!swarmGroupEnabled("overlayActions")) return [];
  const current = surface.current;
  switch (current.screen) {
    case "columns":
      return [
        typeText(" "),
        typeText(KEY.ctrlSpace),
        typeText(KEY.ctrlBackslash),
        typeText(KEY.delete),
        typeText(KEY.backspace),
        typeText("J"),
        typeText("K"),
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.enter),
        typeText(KEY.esc),
      ];
    case "confirm":
      return [typeText("n"), typeText(KEY.esc)];
    case "context-table":
      return [
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.enter),
        typeText(KEY.esc),
        typeText(" "),
      ];
    case "save-export":
      return [
        typeText(KEY.tab),
        typeText(KEY.esc),
        typeText(KEY.backspace),
      ];
    case "prefetch-warning":
      return [typeText(" "), typeText(KEY.enter), typeText(KEY.esc)];
    case "listing-errors":
      return [
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.pageUp),
        typeText(KEY.pageDown),
        typeText(KEY.esc),
      ];
    case "delete-error":
      return [
        typeText("a"),
        typeText("r"),
        typeText("c"),
        typeText("i"),
        typeText(KEY.esc),
      ];
    case "create-target":
      return [
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.esc),
        typeText(KEY.backspace),
      ];
    case "resource-type":
      return [
        typeText(KEY.up),
        typeText(KEY.down),
        typeText(KEY.tab),
        typeText(KEY.enter),
        typeText(KEY.esc),
        typeText(oneOf(TYPE_FRAGMENTS)),
        typeText(KEY.backspace),
      ];
    default:
      return [];
  }
});

export const writeCancelEntrypoints = actions((): Action[] => {
  if (!swarmGroupEnabled("writeCancelEntrypoints")) return [];
  const current = surface.current;
  if (current.overlay !== "none") return [];
  if (!isBrowser()) return [];

  const out: Action[] = [];
  if (current.screen === "resource-list") {
    out.push(typeText("+"));
  }
  if (hasRows() || current.screen === "resource-detail") {
    out.push(typeText("e"), typeText(KEY.delete));
  }
  return out;
});

export const liveWriteCancelEntrypoints = actions((): Action[] => {
  const current = surface.current;
  if (current.overlay !== "none") return [];
  if (!isBrowser()) return [];
  if (!hasRows() && current.screen !== "resource-detail") return [];

  return [typeText(KEY.delete)];
});

export const readOnlyTerminalActions = weighted([
  [40, idle],
  [8, resizeTerminal],
  [20, genericNavigation],
  [25, browserReadOnlyActions],
  [25, overlayActions],
  [8, pickerInput],
  [4, writeCancelEntrypoints],
]);

export const liveReadOnlyTerminalActions = weighted([
  [50, idle],
  [6, resizeTerminal],
  [20, genericNavigation],
  [28, liveBrowserReadOnlyActions],
  [28, overlayActions],
  [8, livePickerInput],
  [2, liveWriteCancelEntrypoints],
]);

// ---- swarm action subsets ---------------------------------------------
//
// With the injected "swarm" profile (see runconfig.ts — the sandbox cannot
// read env vars, so run-sdk-mock.sh generates a wrapper spec that calls
// setRunConfig), each run enables a random SUBSET of the action groups.
// Gating happens INSIDE each group's callback — lazily, after the wrapper
// body has run — by returning [], the same no-op contract the groups
// already use for off-screen states. Weights stay static; a disabled group
// simply never contributes actions.

const sdkMockProfile = swarmProfile();

const sdkMockWeights: Array<[number, typeof idle]> = [
  [50, idle],
  [22, genericNavigation],
  [sdkMockProfile === "detail-heavy" || sdkMockProfile === "export-prefetch" ? 42 : 28, browserReadOnlyActions],
  [sdkMockProfile === "columns-schema" || sdkMockProfile === "resize-overlay" ? 42 : 24, overlayActions],
  [sdkMockProfile === "prompt-aliases" ? 26 : 8, pickerInput],
  [sdkMockProfile === "mutation-cancel" ? 8 : 2, writeCancelEntrypoints],
];
// Excluded from the table entirely when disabled — a zero weight is not a
// reliable "never" for the sampler.
if (!resizeDisabled()) {
  sdkMockWeights.push([sdkMockProfile === "resize-overlay" ? 18 : 8, resizeTerminal]);
}

export const sdkMockTerminalActions = weighted(sdkMockWeights);
