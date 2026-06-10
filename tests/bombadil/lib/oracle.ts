import { surface } from "./extractors.ts";

declare const process: { env: Record<string, string | undefined> };

type Oracle = {
  activeScope: string;
  activeScopeKind: string;
  activeType: string;
  expectedColumns: string[];
  identifiers: string[];
  identifiersByKey: Record<string, string[]>;
  detailKeys: Record<string, string[]>;
  aliases: Record<string, string>;
};

let cachedOracle: Oracle | null | undefined;

export function loadOracle(): Oracle | null {
  if (cachedOracle !== undefined) return cachedOracle;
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
  const known = new Set(oracle.identifiers);
  const current = surface.current;
  for (const identifier of current.list.identifiers) {
    if (!known.has(identifier)) return false;
  }
  if (current.detail.identifier && !known.has(current.detail.identifier)) {
    return false;
  }
  return true;
}

export function visibleBrowserTypeMatchesOracle(): boolean {
  const oracle = loadOracle();
  if (!oracle) return true;
  const current = surface.current;
  if (current.screen !== "resource-list" && current.screen !== "resource-detail") {
    return true;
  }
  return current.typeName === "" || current.typeName === oracle.activeType;
}

export function columnPickerMentionsOracleColumns(): boolean {
  const oracle = loadOracle();
  if (!oracle || surface.current.screen !== "columns") return true;
  const visible = new Set([
    ...surface.current.columns.available,
    ...surface.current.columns.selected,
  ]);
  return oracle.expectedColumns.some((column) => visible.has(column));
}
