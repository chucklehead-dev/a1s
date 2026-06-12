import { extract, type Action } from "@antithesishq/bombadil/terminal";

export type ScreenName =
  | "startup"
  | "device-auth"
  | "resource-type"
  | "resource-list"
  | "resource-detail"
  | "columns"
  | "context-table"
  | "save-export"
  | "prefetch-warning"
  | "listing-errors"
  | "delete-error"
  | "create-target"
  | "confirm"
  | "event-stream"
  | "related"
  | "peek"
  | "unknown";

export type OverlayName =
  | "none"
  | "command"
  | "filter"
  | "columns"
  | "scope"
  | "save/export"
  | "prefetch warning"
  | "listing errors"
  | "delete error"
  | "create target"
  | "confirm"
  | "error"
  | "credential"
  | "encryption"
  | "related"
  | "peek"
  | "events";

export type LastActionKey =
  | "none"
  | "resize"
  | "scroll-up"
  | "scroll-down"
  | "esc"
  | "enter"
  | "tab"
  | "backspace"
  | "delete"
  | "up"
  | "down"
  | "page-up"
  | "page-down"
  | "text"
  | "empty-text"
  | "other";

export type GeneratedActionSafety = {
  quit: boolean;
  ctrlC: boolean;
  submitConfirm: boolean;
};

export type Surface = {
  size: { columns: number; rows: number };
  terminated: boolean;
  rows: string[];
  frame: string;
  nonBlankRows: string[];
  header: string;
  footer: string;
  overlay: OverlayName;
  screen: ScreenName;
  // The ":" command prompt is open over the current body surface; footer help
  // shows the prompt's bindings while it is.
  commandPromptOpen: boolean;
  // The "/" resource filter prompt is open over the list body (🍖/ line).
  filterPromptOpen: boolean;
  crumbs: string[];
  roleAccount: string;
  region: string;
  typeName: string;
  statusLine: string;
  list: {
    identifiers: string[];
    firstIdentifier: string | null;
    loadedCount: number | null;
    loading: boolean;
    fetchingMore: boolean;
    empty: boolean;
    error: boolean;
  };
  detail: {
    identifier: string | null;
    loading: boolean;
    ready: boolean;
    error: boolean;
  };
  columns: {
    available: string[];
    selected: string[];
    duplicates: string[];
    overlap: string[];
  };
  danger: {
    deviceAuth: boolean;
    mutationConfirm: boolean;
    deleteConfirm: boolean;
    submitPrompt: boolean;
    mutationProgress: boolean;
    formattedError: boolean;
    externalEditor: boolean;
  };
  generatedActionSafety: GeneratedActionSafety;
  lastAction: {
    key: LastActionKey;
    text: string | null;
  };
};

// Priority-ordered: overlayFromFrame scans this list against the breadcrumb
// tokens, so "related" must come BEFORE "peek" — a chained related modal over
// a peek renders `<peek> <T> <related>` and the ACTIVE overlay is the related
// modal, not the peek beneath it.
const OVERLAYS: OverlayName[] = [
  "command",
  "columns",
  "scope",
  "save/export",
  "prefetch warning",
  "listing errors",
  "delete error",
  "create target",
  "confirm",
  "error",
  "credential",
  "encryption",
  "related",
  "peek",
  "events",
];

const borderGlyphRE = /[|\+\-\u2500\u2502\u250c\u2510\u2514\u2518]/g;

function trimRight(line: string): string {
  return line.replace(/\s+$/g, "");
}

function compactRows(rows: string[]): string[] {
  return rows.map((row) => row.trim()).filter((row) => row.length > 0);
}

function rowIncludes(frame: string, text: string): boolean {
  return frame.indexOf(text) >= 0;
}

function includesTabComplete(text: string): boolean {
  return /tab\s+complete/.test(text);
}

function frameHasAll(frame: string, texts: string[]): boolean {
  return texts.every((text) => rowIncludes(frame, text));
}

function lower(frame: string): string {
  return frame.toLowerCase();
}

function overlayFromHeader(header: string): OverlayName {
  const match = header.match(/\[([^\]]+)\]/);
  if (!match) return "none";
  const label = match[1] as OverlayName;
  return OVERLAYS.includes(label) ? label : "none";
}

function shellTokens(frame: string): string[] {
  return [...frame.matchAll(/<([^>\n]+)>/g)].map((match) => match[1] ?? "");
}

function overlayFromFrame(header: string, frame: string): OverlayName {
  const legacy = overlayFromHeader(header);
  if (legacy !== "none") return legacy;
  // The `/` resource filter renders as a prompt (no breadcrumb token); its
  // meat-glyph prompt line is the only chrome that proves it is open.
  if (hasFilterPrompt(frame)) return "filter";
  const tokens = shellTokens(frame);
  if (hasCommandPrompt(frame) && tokens.includes("command")) return "command";
  // Scan in OVERLAYS priority order (not token order): the chained
  // related-over-peek breadcrumb is `<peek> <T> <related>` and must read as
  // the related modal, the topmost layer.
  for (const label of OVERLAYS) {
    if (tokens.includes(label)) return label;
  }
  const l = lower(frame);
  if (l.indexOf(" columns ") >= 0 || l.indexOf(" columns-") >= 0) return "columns";
  if (l.indexOf(" scope ") >= 0 || l.indexOf(" scope-") >= 0) return "scope";
  if (l.indexOf(" confirm ") >= 0 || l.indexOf(" confirm-") >= 0) return "confirm";
  return "none";
}

function crumbsFromHeader(header: string): string[] {
  const withoutOverlay = header.replace(/\s+\[[^\]]+\]\s*$/g, "");
  const withoutBadge = withoutOverlay.replace(/^\s*a1s\s*/g, "");
  return withoutBadge
    .split(">")
    .join("\u203a")
    .split("\u203a")
    .map((part) => part.trim())
    .filter((part) => part.length > 0);
}

function crumbsFromFrame(header: string, frame: string): string[] {
  const tokens = shellTokens(frame);
  if (tokens.length > 0) return tokens;
  return crumbsFromHeader(header);
}

function shellField(rows: string[], label: string): string {
  const prefix = label + ":";
  const row = rows.find((candidate) => candidate.trimStart().startsWith(prefix));
  if (!row) return "";
  return row.slice(row.indexOf(prefix) + prefix.length).trim();
}

function nonFooterRows(rows: string[]): string[] {
  return rows
    .slice(1)
    .map((row) => row.trim())
    .filter((row) => row.length > 0)
    .filter((row) => row.indexOf("↑/k") < 0)
    .filter((row) => row.indexOf("↓/j") < 0)
    .filter((row) => row.indexOf("tab switch") < 0)
    .filter((row) => !includesTabComplete(row))
    .filter((row) => row.indexOf("space add") < 0)
    .filter((row) => row.indexOf("space mark") < 0)
    .filter((row) => row.indexOf("enter save") < 0)
    .filter((row) => row.indexOf("q quit") < 0)
    .filter((row) => row.indexOf("? help") < 0);
}

function hasCommandPrompt(frame: string): boolean {
  // The prompt renders as "\u2502\ud83e\udd69 > " (emoji glyph between the border and the
  // caret, with a wide-cell spacing artifact in captures), so bare "|>"/"\u2502>"
  // never matches a real frame. The emoji marker is unambiguous \u2014 it only
  // ever renders in the command prompt line \u2014 so it needs no corroborating
  // "tab complete" hint (which truncates away at narrow widths). Keep the
  // legacy ASCII markers gated on the hint for older captures.
  if (rowIncludes(frame, "\u{1F969}>") || rowIncludes(frame, "\u{1F969} >")) {
    return true;
  }
  return (
    (rowIncludes(frame, "|>") || rowIncludes(frame, "\u2502>")) &&
    includesTabComplete(frame)
  );
}

// The `/` resource-filter prompt line renders as "🍖/ <query>_" in the shell
// prompt slot. The meat glyph is unambiguous chrome — it only ever renders in
// the filter prompt (the command palette uses 🥩). Captures insert a
// wide-cell spacing artifact after the emoji ("🍖 /"), same as the palette's
// "🥩 >" — match both.
function hasFilterPrompt(frame: string): boolean {
  return rowIncludes(frame, "\u{1F356}/") || rowIncludes(frame, "\u{1F356} /");
}

function inferFilteredPicker(rows: string[], frame: string): ScreenName | null {
  if (frame.indexOf("Filter:") < 0 || frame.indexOf("/ filter") < 0) {
    return null;
  }

  const body = nonFooterRows(rows).filter((row) => row.indexOf("Filter:") < 0);
  if (body.some((row) => row.indexOf("AWS::") >= 0)) return "resource-type";
  return "unknown";
}

function hasPickerHelp(frame: string): boolean {
  return (
    (rowIncludes(frame, "/ filter") || includesTabComplete(frame)) &&
    rowIncludes(frame, "enter select")
  );
}

function hasResourceListHelp(frame: string): boolean {
  const l = lower(frame);
  if (l.indexOf("enter select") < 0) return false;
  return (
    l.indexOf(": command") >= 0 ||
    l.indexOf("r refresh") >= 0 ||
    l.indexOf("c columns") >= 0 ||
    l.indexOf("p prefetch") >= 0 ||
    l.indexOf("s save") >= 0
  );
}

// The event-stream pane's header line is unambiguous chrome the pane alone
// draws: "logs(<target>)[1h] N events" / "history(<target>)[1d] N events" as
// the first body row. While the pane's `/` filter prompt replaces that line,
// fall back to the Timestamp|Summary table header corroborated by the
// `<events>` breadcrumb token.
function hasEventStreamBody(frame: string): boolean {
  if (/^│\s*(logs|history)\([^)]*\)\[[^\]]*\]/m.test(frame)) return true;
  if (rowIncludes(frame, "no events in window")) return true;
  if (rowIncludes(frame, "could not load events")) return true;
  return (
    frameHasAll(frame, ["Timestamp", "Summary"]) &&
    shellTokens(frame).includes("events")
  );
}

// The related-references modal title is composited into its frame border;
// the loading/empty placeholders are equally body-specific.
function hasRelatedModalBody(frame: string): boolean {
  return (
    rowIncludes(frame, "Related references") ||
    rowIncludes(frame, "no populated references")
  );
}

// The peek overlay's own depth line ("peek N · <type>") is the body marker;
// the `<peek>` crumb alone is a footer fact and must not decide the screen.
function hasPeekBody(frame: string): boolean {
  return /\bpeek \d+ · /.test(frame);
}

function hasColumnPickerBody(rows: string[], frame: string): boolean {
  // A tall picker cropped or scrolled past its COLUMN/ORDER header
  // (small heights, mid-resize captures) still shows the marked-rows hint
  // line, which is as body-specific as the header pair.
  const hint = rowIncludes(frame, "Marked rows are visible columns");
  const headerPair = frameHasAll(frame, ["COLUMN", "ORDER"]);
  return (
    (headerPair || hint) &&
    (hint || shellTokens(frame).includes("columns"))
  );
}

function resourceTypeRowCount(rows: string[]): number {
  return compactRows(rows).filter((row) => /^([│>]\s*)?AWS::[A-Za-z0-9]+::/.test(row))
    .length;
}

function inferScreen(frame: string, rows: string[]): ScreenName {
  if (
    rowIncludes(frame, "Authorize a1s") ||
    lower(frame).indexOf("waiting for authorization") >= 0
  ) {
    return "device-auth";
  }
  if (rowIncludes(frame, "y/enter confirm") || rowIncludes(frame, "y/enter submit")) {
    return "confirm";
  }
  if (
    rowIncludes(frame, "Delete failed") ||
    rowIncludes(frame, "ignore further errors in this batch")
  ) {
    return "delete-error";
  }
  if (rowIncludes(frame, "Large Prefetch")) {
    return "prefetch-warning";
  }
  if (rowIncludes(frame, "Save / Export") || rowIncludes(frame, "Large Export")) {
    return "save-export";
  }
  if (
    rowIncludes(frame, "Listing Errors") ||
    (rowIncludes(frame, "Reason") && rowIncludes(frame, "Occurred")) ||
    // The grouped-errors table header at widths where "Occurred" truncates
    // away ("…Reason  O│"). Row-anchored so resource lists whose property
    // columns happen to include these names cannot match: their first
    // column is always Identifier, never Group.
    /│\s*Group\s+Scope\s+Region\s+Type\s+Reason/.test(frame)
  ) {
    return "listing-errors";
  }
  if (
    rowIncludes(frame, "Create in RegionScope") ||
    lower(frame).indexOf("create target") >= 0
  ) {
    return "create-target";
  }
  // Ordering matters for the layered surfaces: the event-stream pane replaces
  // the body; the related modal floats over list/detail/peek (so its check
  // must beat the backdrop's "YAML("/"Identifier" markers); the peek replaces
  // the body but a chained related modal renders over it.
  if (hasEventStreamBody(frame)) return "event-stream";
  if (hasRelatedModalBody(frame)) return "related";
  if (hasPeekBody(frame)) return "peek";
  if (rowIncludes(frame, "YAML(")) return "resource-detail";
  if (
    rowIncludes(frame, "Create SDK Credential") ||
    rowIncludes(frame, "Create SDK Profile Credentials") ||
    rowIncludes(frame, "no shared-config profiles found") ||
    rowIncludes(frame, "discovering shared-config profiles") ||
    rowIncludes(frame, "Create AssumeRole Credential") ||
    rowIncludes(frame, "Create SSO Registration Credential") ||
    rowIncludes(frame, "Create SSO Role Credentials") ||
    rowIncludes(frame, "Create Region Scopes") ||
    rowIncludes(frame, "Create Group Scope") ||
    rowIncludes(frame, "Rename Scope Alias") ||
    rowIncludes(frame, "Rename SSO Role Alias") ||
    rowIncludes(frame, "Choose Credential") ||
    rowIncludes(frame, "SSO Registration") ||
    rowIncludes(frame, "Select Region(s)") ||
    rowIncludes(frame, "no credentials configured") ||
    rowIncludes(frame, "no SSO registration credentials configured") ||
    rowIncludes(frame, "no region or group scopes configured") ||
    rowIncludes(frame, "no resource type aliases configured") ||
    frameHasAll(frame, ["Alias", "Provider", "Parent", "Details"]) ||
    frameHasAll(frame, ["Resource Type", "Aliases"]) ||
    frameHasAll(frame, ["Alias", "Account ID", "Role"]) ||
    (frameHasAll(frame, ["Alias", "Kind", "AccountID"]) &&
      (rowIncludes(frame, "Credential") || rowIncludes(frame, "Members"))) ||
    // SSO registration sub-table, matched by its body column headers. The old
    // `!Identifier && Region` catch-all keyed on the shell header's "Region:"
    // field — present on EVERY frame — so any browser frame whose Identifier
    // header was occluded (post-resize repaint damage, horizontal pan)
    // classified as context-table and fired footerHelpMatchesSurface falsely.
    // Screen inference must be body-marker based; header facts never prove
    // the body changed.
    frameHasAll(frame, ["Alias", "Region", "Credentials", "Start URL"])
  ) {
    return "context-table";
  }
  if (
    (rowIncludes(frame, "Available") && rowIncludes(frame, "Selected")) ||
    hasColumnPickerBody(rows, frame)
  ) {
    return "columns";
  }
  if (hasCommandPrompt(frame)) return "resource-type";
  if (rowIncludes(frame, "Resource Type")) return "resource-type";
  if (hasPickerHelp(frame) && resourceTypeRowCount(rows) >= 2) return "resource-type";
  if (
    rowIncludes(frame, "could not load resources") ||
    rowIncludes(frame, "no resources of this type")
  ) {
    return "resource-list";
  }
  if (hasResourceListHelp(frame)) return "resource-list";
  if (rowIncludes(frame, "Identifier")) return "resource-list";

  const filteredPicker = inferFilteredPicker(rows, frame);
  if (filteredPicker !== null) return filteredPicker;

  const header = rows[0] ?? "";
  const second = rows.slice(1).find((row) => row.trim().length > 0)?.trim() ?? "";
  if (header.indexOf("AWS::") >= 0 && second.length > 0) {
    return "resource-detail";
  }
  if (lower(frame).indexOf("starting") >= 0) return "startup";
  return "unknown";
}

function lastActionKey(action: Action | null): { key: LastActionKey; text: string | null } {
  if (action === null) return { key: "none", text: null };
  if ("Resize" in action) return { key: "resize", text: null };
  if ("ScrollUp" in action) return { key: "scroll-up", text: null };
  if ("ScrollDown" in action) return { key: "scroll-down", text: null };
  if ("PressKey" in action) return { key: "other", text: String(action.PressKey.code) };
  if (!("TypeText" in action)) return { key: "other", text: null };

  const text = action.TypeText.text;
  switch (text) {
    case "":
      return { key: "empty-text", text };
    case "\x1b":
      return { key: "esc", text };
    case "\r":
      return { key: "enter", text };
    case "\x09":
      return { key: "tab", text };
    case "\x7f":
      return { key: "backspace", text };
    case "\x1b[3~":
      return { key: "delete", text };
    case "\x1b[A":
      return { key: "up", text };
    case "\x1b[B":
      return { key: "down", text };
    case "\x1b[5~":
      return { key: "page-up", text };
    case "\x1b[6~":
      return { key: "page-down", text };
    default:
      return text.length > 0 ? { key: "text", text } : { key: "other", text };
  }
}

function parseList(frame: string, rows: string[]) {
  const headerIndex = rows.findIndex((row) => row.indexOf("Identifier") >= 0);
  const identifiers: string[] = [];
  if (headerIndex >= 0) {
    const identifierSpan = tableColumnSpan(rows[headerIndex] ?? "", "Identifier");
    for (const row of rows.slice(headerIndex + 1)) {
      const trimmed = row.trim();
      if (trimmed.length === 0) continue;
      // The body box's bottom border ends the table; anything after it is
      // footer chrome (breadcrumbs, help) that must never parse as a row.
      // Without this stop, a list tall enough to fill the body leaked the
      // border line and the type breadcrumb into the identifier set.
      if (trimmed.startsWith("└")) break;
      if (!trimmed.startsWith("│")) continue;
      if (isListNonRow(trimmed)) continue;
      // Substring, not exact, match: the Identifier-column slice can clip
      // the placeholder's first character ("oading…"), which the exact
      // isListNonRow check misses.
      if (trimmed.indexOf("loading") >= 0) continue;
      if (trimmed.indexOf("loaded") >= 0) continue;
      if (trimmed.indexOf("more below") >= 0) continue;
      if (trimmed.indexOf("fetching more") >= 0) continue;
      if (trimmed.indexOf("could not load") >= 0) continue;
      if (trimmed.indexOf("no resources of this type") >= 0) continue;
      const cells = splitTableRow(trimmed);
      const identifier = identifierSpan
        ? row.slice(identifierSpan.start, identifierSpan.end).trim()
        : cells[0] ?? "";
      if (isListNonRow(identifier)) continue;
      // A centered modal (columns, related, save/export, error) composites
      // over the list body: its frame rows slice into the Identifier span as
      // border fragments ("┌────", "│ Field…"). Border glyphs never appear in
      // real identifiers, so any hit means modal chrome, not a row.
      if (/[│┌┐└┘─]/.test(identifier)) continue;
      if (identifier.length > 0 && identifier !== "Identifier") {
        identifiers.push(identifier);
      }
    }
  }

  const loadedMatch = frame.match(/(\d+)\s+loaded/);
  const loading = frame.indexOf("loading") >= 0;
  const fetchingMore = frame.indexOf("fetching more") >= 0;
  const empty = frame.indexOf("no resources of this type") >= 0;
  const error = frame.indexOf("could not load resources") >= 0;

  return {
    identifiers,
    firstIdentifier: identifiers[0] ?? null,
    loadedCount: loadedMatch ? Number(loadedMatch[1]) : null,
    loading,
    fetchingMore,
    empty,
    error,
  };
}

function tableColumnSpan(
  header: string,
  title: string,
): { start: number; end: number } | null {
  const start = header.indexOf(title);
  if (start < 0) return null;
  const afterTitle = start + title.length;
  const rest = header.slice(afterTitle);
  const next = rest.match(/\s{2,}\S/);
  if (!next || next.index === undefined) return { start, end: header.length };
  return { start, end: afterTitle + next.index + next[0].length - 1 };
}

function splitTableRow(row: string): string[] {
  return row
    .replace(/^[\s|\u2502]+/, "")
    .split(/\s{2,}/)
    .map((cell) => cell.trim())
    .filter((cell) => cell.length > 0);
}

function isListNonRow(row: string): boolean {
  const l = row.toLowerCase();
  return (
    row === "loading…" ||
    row === "loading..." ||
    l.indexOf("↑/k") >= 0 ||
    l.indexOf("↓/j") >= 0 ||
    l.indexOf("enter select") >= 0 ||
    l.indexOf("esc back") >= 0 ||
    l.indexOf("? help") >= 0 ||
    l.indexOf(": command") >= 0 ||
    l.indexOf("r refresh") >= 0 ||
    l.indexOf("e errors") >= 0 ||
    l.indexOf("p prefetch") >= 0 ||
    l.indexOf("c columns") >= 0 ||
    l.indexOf("s save") >= 0 ||
    l.indexOf("+ create") >= 0 ||
    l.indexOf("e edit") >= 0 ||
    l.indexOf("del delete") >= 0 ||
    l.indexOf("space mark") >= 0 ||
    l.indexOf("space toggle") >= 0 ||
    l.indexOf("ctrl+space") >= 0 ||
    l.indexOf("ctrl+\\") >= 0 ||
    l.indexOf("enter export") >= 0 ||
    l.indexOf("enter continue") >= 0 ||
    l.indexOf("prefetch cancelled") >= 0 ||
    l.indexOf("q quit") >= 0
  );
}

function parseDetail(screen: ScreenName, rows: string[], frame: string) {
  const compact = compactRows(rows);
  const identifier = screen === "resource-detail" ? detailIdentifier(rows, compact, frame) : null;
  const loading = screen === "resource-detail" && frame.indexOf("loading") >= 0;
  const error = frame.indexOf("could not load resource detail") >= 0;
  const ready =
    screen === "resource-detail" &&
    !loading &&
    (frame.indexOf(":") >= 0 ||
      frame.indexOf("(no properties returned)") >= 0 ||
      error);
  return { identifier, loading, ready, error };
}

function detailIdentifier(rows: string[], compact: string[], frame: string): string | null {
  const yamlTitle = frame.match(/YAML\([^/\n]+\/([^)]+)\)/);
  if (yamlTitle?.[1]) return yamlTitle[1];
  const boxHeader = rows.findIndex((row) => row.indexOf("YAML(") >= 0);
  if (boxHeader >= 0) {
    for (const row of rows.slice(boxHeader + 1)) {
      const cleaned = row.replace(borderGlyphRE, " ").trim();
      if (cleaned.length === 0) continue;
      if (cleaned.indexOf(":") >= 0) continue;
      return cleaned;
    }
  }
  return compact[1] ?? null;
}

function cleanColumnItem(value: string): string | null {
  const cleaned = value
    .replace(borderGlyphRE, " ")
    .replace(/[\u25b8*>]/g, " ")
    .trim();
  if (cleaned.length === 0) return null;
  if (cleaned === "Available" || cleaned === "Selected") return null;
  if (cleaned === "No items." || cleaned === "No items") return null;
  if (cleaned.indexOf("No items") >= 0) return null;
  if (cleaned === "items" || /^\d+$/.test(cleaned)) return null;
  if (/^\d+\s+items\b/.test(cleaned)) return null;
  if (cleaned === "tab" || cleaned === "space" || cleaned === "delete") return null;
  const firstWord = cleaned.split(/\s+/)[0] ?? "";
  if (!/^[A-Za-z][A-Za-z0-9_.:-]*$/.test(firstWord)) return null;
  return firstWord;
}

function parseColumns(rows: string[]) {
  const single = parseSingleTableColumns(rows);
  if (single !== null) return single;

  const headerIndex = rows.findIndex(
    (row) => row.indexOf("Available") >= 0 && row.indexOf("Selected") >= 0,
  );
  if (headerIndex < 0) {
    return { available: [], selected: [], duplicates: [], overlap: [] };
  }

  const header = rows[headerIndex] ?? "";
  const counts = columnItemCounts(rows[headerIndex + 1] ?? "");
  const separatorStart = rows
    .slice(headerIndex + 1)
    .map((row) => {
      const separator = row.indexOf("\u2502");
      if (separator < 0) return -1;
      const right = row.slice(separator + 1);
      const firstRight = right.search(/\S/);
      return firstRight >= 0 ? separator + 1 + firstRight : -1;
    })
    .find((index) => index >= 0);
  const selectedStart =
    separatorStart ??
    Math.max(header.indexOf("Selected"), Math.floor(header.length / 2));
  const available: string[] = [];
  const selected: string[] = [];

  for (const row of rows.slice(headerIndex + 1)) {
    if (row.indexOf("tab switch") >= 0) break;
    if (row.indexOf("loaded") >= 0) break;
    const separator = row.indexOf("\u2502");
    const leftText = separator >= 0 ? row.slice(0, separator) : row.slice(0, selectedStart);
    const rightText = separator >= 0 ? row.slice(separator + 1) : row.slice(selectedStart);
    const left = cleanColumnItem(leftText);
    const right = cleanColumnItem(rightText);
    if (left && (counts.available === null || available.length < counts.available)) {
      available.push(left);
    }
    if (right && (counts.selected === null || selected.length < counts.selected)) {
      selected.push(right);
    }
    if (
      (counts.available === null || available.length >= counts.available) &&
      (counts.selected === null || selected.length >= counts.selected)
    ) {
      break;
    }
  }

  const all = [...available, ...selected];
  const seen = new Set<string>();
  const duplicates: string[] = [];
  for (const item of all) {
    if (seen.has(item) && !duplicates.includes(item)) duplicates.push(item);
    seen.add(item);
  }
  const selectedSet = new Set(selected);
  const overlap = available.filter((item) => selectedSet.has(item));
  return { available, selected, duplicates, overlap };
}

function parseSingleTableColumns(rows: string[]) {
  const headerIndex = rows.findIndex(
    (row) =>
      row.indexOf("COLUMN") >= 0 &&
      row.indexOf("ORDER") >= 0,
  );
  if (headerIndex < 0) return null;

  const available: string[] = [];
  const selected: string[] = [];

  for (const row of rows.slice(headerIndex + 1)) {
    if (row.indexOf("Marked rows are visible columns") >= 0) break;
    if (row.indexOf("<command>") >= 0 || row.indexOf(" loaded") >= 0) break;
    const noAnsi = row.replace(/\x1b\[[0-9;]*m/g, "").trim();
    if (/^\+[-+]+\+$/.test(noAnsi)) break;
    const cleaned = noAnsi.replace(/[|\u2500\u2502\u250c\u2510\u2514\u2518]/g, " ").trim();
    if (cleaned.length === 0) continue;
    if (/^[\u250c\u2514]?\u2500+[\u2510\u2518]?$/.test(cleaned)) break;

    const match = cleaned.match(/^(?:>\s*)?(\*)?\s*([A-Za-z][A-Za-z0-9_.:-]*)\s+(-|\d+)\b/);
    if (!match) continue;
    const marked = Boolean(match[1]);
    const name = match[2] ?? "";
    if (name === "COLUMN" || name.length === 0) continue;
    if (marked) selected.push(name);
    else available.push(name);
  }

  const all = [...available, ...selected];
  const seen = new Set<string>();
  const duplicates: string[] = [];
  for (const item of all) {
    if (seen.has(item) && !duplicates.includes(item)) duplicates.push(item);
    seen.add(item);
  }
  const selectedSet = new Set(selected);
  const overlap = available.filter((item) => selectedSet.has(item));
  return { available, selected, duplicates, overlap };
}

function columnItemCounts(row: string): { available: number | null; selected: number | null } {
  const counts = [...row.matchAll(/(\d+)\s+items?/g)].map((match) => Number(match[1]));
  return {
    available: Number.isFinite(counts[0]) ? counts[0] : null,
    selected: Number.isFinite(counts[1]) ? counts[1] : null,
  };
}

function parseDanger(frame: string, rows: string[]) {
  const l = lower(frame);
  return {
    deviceAuth:
      rowIncludes(frame, "Authorize a1s") ||
      (l.indexOf("device") >= 0 && l.indexOf("authorization") >= 0) ||
      l.indexOf("waiting for authorization") >= 0,
    mutationConfirm:
      l.indexOf("submit this resource") >= 0 ||
      l.indexOf("permanently deletes") >= 0 ||
      l.indexOf("json patch") >= 0,
    deleteConfirm: l.indexOf("permanently deletes") >= 0,
    submitPrompt: l.indexOf("y/enter submit") >= 0 || l.indexOf("y/enter confirm") >= 0,
    // Scoped to the status/toast line: mutation progress is app chrome
    // ("deleting my-bucket…" in the footer), while resource DATA freely
    // contains these words — generated worlds render LifeCycleState cells
    // like "deleting" in the body, which must never read as progress.
    mutationProgress: /\b(creating|updating|deleting)\b/.test(
      lower(parseStatus(rows)),
    ),
    externalEditor:
      l.indexOf("a1s-edit-") >= 0 ||
      l.indexOf("a1s-create-") >= 0 ||
      l.indexOf("# edit ") >= 0 ||
      l.indexOf("# create ") >= 0 ||
      l.indexOf("save & close to review the diff") >= 0,
    formattedError:
      l.indexOf("could not load") >= 0 ||
      l.indexOf("does not support listing") >= 0 ||
      l.indexOf("access denied") >= 0 ||
      l.indexOf("throttl") >= 0 ||
      l.indexOf("schema unavailable") >= 0 ||
      frame.indexOf("!") >= 0,
  };
}

function actionSafety(action: Action | null): GeneratedActionSafety {
  const text = action && "TypeText" in action ? action.TypeText.text : "";
  return {
    quit: text === "q",
    ctrlC: text === "\x03",
    submitConfirm: text === "y",
  };
}

function parseStatus(rows: string[]): string {
  const nonBlank = compactRows(rows);
  for (let i = nonBlank.length - 1; i >= 0; i -= 1) {
    const row = nonBlank[i] ?? "";
    // Skip the footer help row to land on the toast/breadcrumb line above it.
    // Help rows join bindings with " • " and (unless truncated away) end with
    // "? help"; the legacy " up …" + " quit" pair predates the quit binding's
    // removal and is kept for older captures.
    if (row.indexOf(" • ") >= 0) continue;
    if (row.indexOf("? help") >= 0) continue;
    if (row.indexOf(" up ") >= 0 && row.indexOf(" quit") >= 0) continue;
    return row;
  }
  return "";
}

function parseFooter(rows: string[], frame: string): string {
  if (hasCommandPrompt(frame)) {
    for (let i = rows.length - 1; i >= 0; i -= 1) {
      const row = rows[i] ?? "";
      if (includesTabComplete(row)) return row;
    }
  }
  return rows.slice(Math.max(0, rows.length - 4)).join("\n");
}

export const surface = extract<Surface>((state) => {
  const rows = state.rows.map(trimRight);
  const frame = rows.join("\n");
  const header = rows[0] ?? "";
  const footer = parseFooter(rows, frame);
  const overlay = overlayFromFrame(header, frame);
  const screen = inferScreen(frame, rows);
  const crumbs = crumbsFromFrame(header, frame);
  const typeName = crumbs.find((crumb) => crumb.indexOf("AWS::") >= 0) ?? "";
  const region =
    crumbs.find((crumb) => /^[a-z]{2}-[a-z]+-\d+$/.test(crumb)) ??
    shellField(rows, "Region");
  const roleAccount =
    crumbs.find((crumb) => crumb.indexOf("@") >= 0) ??
    shellField(rows, "Account");
  const list = parseList(frame, rows);
  const detail = parseDetail(screen, rows, frame);
  const columns = parseColumns(rows);
  const danger = parseDanger(frame, rows);

  return {
    size: state.size,
    terminated: state.terminated,
    rows,
    frame,
    nonBlankRows: compactRows(rows),
    header,
    footer,
    overlay,
    screen,
    commandPromptOpen: hasCommandPrompt(frame),
    filterPromptOpen: hasFilterPrompt(frame),
    crumbs,
    roleAccount,
    region,
    typeName,
    statusLine: parseStatus(rows),
    list,
    detail,
    columns,
    danger,
    generatedActionSafety: actionSafety(state.lastAction),
    lastAction: lastActionKey(state.lastAction),
  };
});

export const screenName = extract<ScreenName>((state) => {
  const rows = state.rows.map(trimRight);
  const frame = rows.join("\n");
  return inferScreen(frame, rows);
});

// frameSettled reports whether the capture shows a complete shell surface:
// the fixed header (a row starting with "Scope:") AND a closed body box
// (both the top "┌" and bottom "└" border rows visible). Mid-repaint
// captures — resize tears, half-painted overlays, borders scrolled out of
// view — fail this check, so oracle CONTENT properties guard on it and only
// assert against frames the app finished drawing. Process/termination/safety
// properties must NOT use it: those hold on every frame, settled or not.
export function frameSettled(): boolean {
  const rows = surface.current.rows;
  const hasHeader = rows.some((row) => row.trimStart().startsWith("Scope:"));
  const hasBodyTop = rows.some((row) => row.trimStart().startsWith("┌"));
  const hasBodyBottom = rows.some((row) => row.trimStart().startsWith("└"));
  return hasHeader && hasBodyTop && hasBodyBottom;
}
