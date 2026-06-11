// Run configuration injected by a GENERATED wrapper spec.
//
// The Bombadil spec sandbox exposes neither process.env nor require/fs —
// verified against the source-built binary with module-load and
// evaluation-time probes (both see no `process`, and
// `Function("return require")` throws). Environment variables therefore
// never reach a spec, so run-sdk-mock.sh generates a tiny spec that calls
// setRunConfig() with literal values and re-exports the real spec.
//
// ESM import hoisting evaluates the real spec's modules BEFORE the wrapper
// body runs, so consumers must read this config lazily — inside action and
// property callbacks — never at module load.

export type RunConfig = {
  profile: string;
  actionSeed: number;
  noResize: boolean;
  // The materialized oracle.json content, inlined by the wrapper because the
  // sandbox cannot read files. Typed loosely here to avoid an import cycle;
  // oracle.ts narrows it.
  oracle: unknown;
};

const config: RunConfig = {
  profile: "list-basic",
  actionSeed: 1,
  noResize: false,
  oracle: null,
};

export function setRunConfig(next: Partial<RunConfig>): void {
  Object.assign(config, next);
}

export function currentRunConfig(): RunConfig {
  return config;
}
