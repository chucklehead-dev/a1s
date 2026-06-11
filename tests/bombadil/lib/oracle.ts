import { frameSettled, surface } from "./extractors.ts";
import { currentRunConfig } from "./runconfig.ts";

declare const process: { env: Record<string, string | undefined> };

export type Oracle = {
  activeScope: string;
  activeScopeKind: string;
  activeType: string;
  expectedColumns: string[];
  identifiers: string[];
  // The identifier union across EVERY generated type. The action vocabulary
  // includes the type palette, so runs legitimately switch the browsed type;
  // visible rows then must come from the world's universe, not the startup
  // type's `identifiers` slice. Optional for older oracle files.
  allIdentifiers?: string[];
  identifiersByKey: Record<string, string[]>;
  detailKeys: Record<string, string[]>;
  aliases: Record<string, string>;
};

let cachedOracle: Oracle | null | undefined;

export function loadOracle(): Oracle | null {
  if (cachedOracle !== undefined) return cachedOracle;
  // Preferred path: the generated wrapper spec inlines the oracle content
  // (the sandbox exposes neither process.env nor fs — see runconfig.ts).
  const injected = currentRunConfig().oracle;
  if (injected) {
    cachedOracle = injected as Oracle;
    return cachedOracle;
  }
  // Legacy path for runners that do expose an environment to specs.
  if (typeof process === "undefined") {
    cachedOracle = null;
    return cachedOracle;
  }
  const path = process.env.A1S_BOMBADIL_ORACLE;
  if (!path) {
    cachedOracle = null;
    return cachedOracle;
  }
  cachedOracle = JSON.parse(readFile(path)) as Oracle;
  return cachedOracle;
}

function readFile(path: string): string {
  const requireFn = Function("return require")() as (
    module: string,
  ) => { readFileSync(path: string, encoding: "utf8"): string };
  return requireFn("fs").readFileSync(path, "utf8");
}

export function visibleIdentifiersComeFromOracle(): boolean {
  const oracle = loadOracle();
  if (!oracle) return true;
  if (!frameSettled()) return true;
  // Only browser surfaces show resource identifiers. Other screens (the
  // columns picker in particular, whose rows are COLUMN NAMES and include
  // the literal "Identifier" header the list extractor anchors on) would
  // assert chrome against the oracle.
  const screen = surface.current.screen;
  if (screen !== "resource-list" && screen !== "resource-detail") return true;
  // Multi-type worlds switch the browsed type via the palette, so membership
  // is asserted against the world's full identifier universe (allIdentifiers)
  // when the generator provides it — the startup type's set alone fired
  // falsely after a legitimate type switch (swarm seed 22).
  const known = new Set([
    ...oracle.identifiers,
    ...(oracle.allIdentifiers ?? []),
  ]);
  const current = surface.current;
  for (const identifier of current.list.identifiers) {
    if (!matchesKnownIdentifier(known, identifier)) return false;
  }
  if (
    current.detail.identifier &&
    !matchesKnownIdentifier(known, current.detail.identifier)
  ) {
    return false;
  }
  return true;
}

// matchesKnownIdentifier accepts exact oracle identifiers and their
// ellipsis-truncated renderings: a narrow Identifier column truncates cells
// to "promptver…", which must match by prefix, not byte equality.
function matchesKnownIdentifier(known: Set<string>, identifier: string): boolean {
  if (known.has(identifier)) return true;
  if (!identifier.endsWith("…")) return false;
  const prefix = identifier.slice(0, -1);
  if (prefix.length === 0) return false;
  for (const candidate of known) {
    if (candidate.startsWith(prefix)) return true;
  }
  return false;
}

export function visibleBrowserTypeMatchesOracle(): boolean {
  const oracle = loadOracle();
  if (!oracle) return true;
  if (!frameSettled()) return true;
  const current = surface.current;
  if (current.screen !== "resource-list" && current.screen !== "resource-detail") {
    return true;
  }
  if (current.typeName === "") return true;
  // The action vocabulary includes the type palette, so multi-type worlds
  // legitimately switch the browsed type mid-run. The invariant is that the
  // visible type is one the WORLD defines — never something invented — not
  // that it stays the startup type forever.
  if (current.typeName === oracle.activeType) return true;
  for (const typeName of Object.values(oracle.aliases)) {
    if (current.typeName === typeName) return true;
  }
  return false;
}

export function columnPickerMentionsOracleColumns(): boolean {
  const oracle = loadOracle();
  if (!oracle) return true;
  if (!frameSettled()) return true;
  if (surface.current.screen !== "columns") return true;
  // expectedColumns describes the STARTUP type's schema. After a palette
  // type switch the picker shows the new type's columns, which the oracle
  // does not model — only assert while the active-type crumb is visible.
  if (surface.current.typeName !== oracle.activeType) return true;
  const visible = new Set([
    ...surface.current.columns.available,
    ...surface.current.columns.selected,
  ]);
  // A half-painted picker (a single row extracted mid-transition) proves
  // nothing about oracle mention; assert only once the picker shows at
  // least two column rows.
  if (visible.size < 2) return true;
  return oracle.expectedColumns.some((column) => visible.has(column));
}
