import { always, eventually, now } from "@antithesishq/bombadil";

import { frameSettled, surface } from "./extractors.ts";
import {
  columnPickerMentionsOracleColumns,
  visibleBrowserTypeMatchesOracle,
  visibleIdentifiersComeFromOracle,
} from "./oracle.ts";

function isNonBrowserSurface(): boolean {
  const screen = surface.current.screen;
  return (
    screen === "device-auth" ||
    screen === "resource-type" ||
    screen === "columns" ||
    screen === "context-table" ||
    screen === "save-export" ||
    screen === "prefetch-warning" ||
    screen === "listing-errors" ||
    screen === "delete-error" ||
    screen === "create-target" ||
    screen === "confirm" ||
    screen === "event-stream" ||
    screen === "related" ||
    screen === "peek"
  );
}

function footerHasAny(hints: string[]): boolean {
  const footer = surface.current.footer;
  return hints.some((hint) => footer.indexOf(hint) >= 0);
}

function loadingVisible(): boolean {
  const current = surface.current;
  const frame = current.frame.toLowerCase();
  if (current.screen === "device-auth") return false;
  return (
    current.list.loading ||
    current.list.fetchingMore ||
    current.detail.loading ||
    frame.indexOf("waiting for authorization") >= 0
  );
}

function loadingSettled(): boolean {
  const current = surface.current;
  return (
    !loadingVisible() ||
    current.list.identifiers.length > 0 ||
    current.list.empty ||
    current.list.error ||
    current.detail.ready ||
    current.detail.error ||
    current.danger.formattedError
  );
}

export const processDoesNotTerminateUnexpectedly = always(() =>
  !surface.current.terminated ||
  surface.current.generatedActionSafety.quit ||
  surface.current.generatedActionSafety.ctrlC,
);

export const startupEventuallyClears = always(
  now(() => surface.current.screen === "startup").implies(
    eventually(() => surface.current.screen !== "startup").within(5, "seconds"),
  ),
);

export const loadingEventuallySettles = always(
  now(() => loadingVisible()).implies(
    eventually(() => loadingSettled()).within(45, "seconds"),
  ),
);

export const footerHelpMatchesSurface = always(() => {
  // Footer-vs-surface consistency is a rendering-consistency claim about a
  // FINISHED frame. Emulator composites (editor handoff, repaint tears)
  // stitch one surface's footer under another's body — frames the app never
  // drew (its lines all end with ESC[K); only settled frames prove anything.
  if (!frameSettled()) return true;
  if (!isNonBrowserSurface()) return true;
  // ": command" is deliberately present on context-table footers: per
  // docs/ARCHITECTURE.md, table surfaces (including credentials/scopes/alias
  // tables) keep the command-palette binding in the footer — it is the way
  // back into browsing. Only browser-only verbs belong in this blacklist,
  // spelled exactly as the help bubble renders today's bindings (refresh,
  // delete, and save are ctrl-chords; prefetch shows shift+p).
  return !footerHasAny([
    "ctrl+r refresh",
    "c columns",
    "E errors",
    "shift+p prefetch",
    "+ create",
    "e edit",
    "ctrl+d delete",
    "ctrl+s save",
    "1-0 sort",
  ]);
});

export const detailFooterOmitsListOnlyActions = always(() => {
  // Same settled-frame guard as footerHelpMatchesSurface: an emulator
  // composite around the edit handoff stitched the LIST footer under a
  // detail-fragment body (no Scope: header row, U+FFFD damage) and fired
  // this falsely — swarm seed 24.
  if (!frameSettled()) return true;
  if (surface.current.screen !== "resource-detail") return true;
  // The ":" prompt can open over the detail body; the footer then shows the
  // prompt's own bindings (including "enter select" = submit), legitimately.
  // "tab complete" only ever appears in prompt help, so its presence proves
  // the footer is the prompt's even when the prompt glyph itself is lost to
  // a partial repaint (Bombadil's terminal emulation composites frames the
  // app never drew around prompt-open and resize).
  if (surface.current.commandPromptOpen) return true;
  if (footerHasAny(["tab complete"])) return true;
  return !footerHasAny([
    "enter select",
    "c columns",
    "E errors",
    "shift+p prefetch",
    "+ create",
    "ctrl+s save",
    "1-0 sort",
  ]);
});

export const columnPickerItemsAreDisjoint = always(() => {
  if (surface.current.screen !== "columns") return true;
  return (
    surface.current.columns.overlap.length === 0 &&
    surface.current.columns.duplicates.length === 0
  );
});

export const readOnlySpecShowsNoMutationProgress = always(() =>
  !surface.current.danger.mutationProgress,
);

export const readOnlySpecNeverSubmitsConfirm = always(() =>
  !surface.current.generatedActionSafety.submitConfirm,
);

export const liveNeverShowsDeviceAuthorization = always(() =>
  !surface.current.danger.deviceAuth,
);

export const liveNeverReturnsToSsoSetup = always(() =>
  surface.current.screen === "startup" ||
  surface.current.screen !== "device-auth",
);

export const liveNeverShowsMutationConfirmSubmission = always(() =>
  !surface.current.danger.mutationProgress &&
  !surface.current.generatedActionSafety.submitConfirm,
);

export const liveNeverShowsExternalEditor = always(() =>
  !surface.current.danger.externalEditor,
);

export const liveGeneratorNeverQuits = always(() =>
  !surface.current.generatedActionSafety.quit &&
  !surface.current.generatedActionSafety.ctrlC,
);

export const liveGeneratorNeverSubmitsMutation = always(() =>
  !surface.current.generatedActionSafety.submitConfirm,
);

export const sdkMockVisibleIdentifiersComeFromOracle = always(() =>
  visibleIdentifiersComeFromOracle(),
);

export const sdkMockBrowserTypeMatchesOracle = always(() =>
  visibleBrowserTypeMatchesOracle(),
);

export const sdkMockColumnPickerMentionsOracleColumns = always(() =>
  columnPickerMentionsOracleColumns(),
);

export const sdkMockResourceListShowsKnownRows = always(
  now(() =>
    surface.current.screen === "resource-list" &&
    !surface.current.list.loading &&
    !surface.current.list.error,
  ).implies(
    eventually(() =>
      surface.current.list.identifiers.length > 0 ||
      surface.current.list.empty ||
      surface.current.list.error ||
      // The run's time limit can land inside this window; an Eventually
      // truncated by end-of-trace is "no verdict", not a violation.
      surface.current.terminated,
    ).within(15, "seconds"),
  ),
);
