# README review — pre-public editorial + accuracy pass

Reviewed at HEAD `c313141` against the live key dispatch
(`internal/app/keys/keys.go`, the svc packages' `SurfaceHelpRows` exports,
`cmd/a1s/service_actions.go` / `model_service_actions.go`, and
`cmd/a1s/screen_help.go`). Findings are ordered by impact. Line numbers
reference the current `README.md`.

---

## P0 — Accuracy errors (fix before anything else)

### 1. DynamoDB scan key is wrong — and the documented key now does something else

**README:185–186 and README:193** say scan is `ctrl+s` on the query form.
The scan key moved to `shift+s`; `ctrl+s` is now the universal save-to-file
hotkey, which in the results phase **saves the selected item's JSON to a
file** (`internal/app/svc/dynamodb/component.go:332` binds `S` = scan;
`component.go:396–397` documents: "Scan sits on the literal shift+s: ctrl+s
(km.Save) is the universal save-to-file hotkey"). This is the worst kind of
staleness: scan is the cost-gated operation, and the README points the
cost-sensitive verb at a different action.

Replace README:185–187 with:

```markdown
**Scan** is the explicit fallback: `shift+s` shows a cost warning.
Confirming runs a `Scan` with a 1-page cap; `m` loads the next page.
```

Replace the README:188–197 key table with (matches
`svcdynamo.SurfaceHelpRows`):

```markdown
| Key | Phase | Action |
|-----|-------|--------|
| `enter` | Resource list | Open viewer |
| `tab` | Query form | Cycle field focus |
| `enter` | Query form | Run query |
| `shift+s` | Viewer | Scan (cost-gated); `m` loads the next page |
| `y` | Results | Item JSON detail |
| `e` | Results | Edit item in `$EDITOR` → diff → PutItem |
| `+` | Results | Create item via `$EDITOR` |
| `ctrl+s` | Results | Save selected item JSON to a file |
| `U` | Results | Create item from a file |
| `esc` | Results / detail | Back to query form / results |
```

### 2. Kinesis table is missing the save/from-file pair

**README:210–220.** `svckinesis.SurfaceHelpRows`
(`internal/app/svc/kinesis/screen_shards.go:185–196`) documents two rows the
README lacks. Add to the Kinesis table:

```markdown
| `ctrl+s` | Stream pane | Save record body to a file |
| `U` | Stream pane | Produce a record from a file |
```

### 3. SQS table is missing the save/from-file pair

**README:239–247.** `svcsqs.SurfaceHelpRows`
(`internal/app/svc/sqs/screen_poll_update.go:190–200`) documents two rows the
README lacks. Add to the SQS table:

```markdown
| `ctrl+s` | Results | Save message body to a file |
| `U` | Results | Send a message from a file |
```

### 4. S3 table is missing the in-browser filter

**README:157–167.** The object browser has a `/` filter
(`cmd/a1s/model_s3.go:179–182`, `s3FilterBinding`; rendered in
`s3BrowserHelpBindings`). Add to the S3 table:

```markdown
| `/` | Filter objects and prefixes in the current listing |
```

### 5. Alias table is no longer read-only

**README:410–412** ("Use `aliases` to open the read-only alias table").
The `:aliases` table is now a full editor: `+` adds, `enter` edits, `ctrl+d`
deletes with confirm (`internal/app/contexts/table.go:217–231`), with
namespace validation shared with the `alias` palette command
(`contexts.ValidateResourceTypeAlias`). Replace the paragraph with:

```markdown
Run `aliases` from the command palette to open the alias table: `+` adds an
alias, `enter` edits the selected one, and `ctrl+d` deletes it (with
confirmation). Aliases are also stored in `config.yaml` under
`resourceTypeAliases`, where they can be edited directly.
```

### 6. SNS publish flow is described in the wrong order

**README:255–262.** The flow is: parameter form first (subject; FIFO group
and dedup IDs), then `$EDITOR` for the body, then a confirm step showing the
topic's subscriber count (`internal/app/svc/sns/screen_publish.go:96–100`,
"starts by showing the parameter form (PhaseForm), then moves to the editor").
The subject is a form field, not part of the editor buffer. Replace
README:255–257 prose with:

```markdown
Press `+` on an `AWS::SNS::Topic` row to **publish**. a1s opens a parameter
form (subject; FIFO topics also require a message group ID), then `$EDITOR`
for the message body, then a confirm step that shows the topic's subscriber
count before sending.
```

…and the table row's action with "Publish to topic (form → `$EDITOR` body →
confirm)".

### 7. CloudWatch Metrics section is missing half the surface

**README:324–332** describes only the fixed 2×2 preset grid. Missing, all
shipped:

- `tab`/`shift+tab` cycles a type's **named views** when more than one is
  configured (`internal/app/metrics/screen_pane.go:232–239`).
- A `metrics:` config section: `metrics.views` (per-type named view lists)
  and `metrics.custom` (free-standing CloudWatch views with literal
  dimensions) — `docs/CONFIGURATION.md:223–268`.
- The `:metrics <name>` palette command opens a custom view; bare `:metrics`
  lists configured names (`cmd/a1s/command_palette.go:88–98, 250–272`).

Append to the section:

```markdown
Press `tab` to cycle between a type's metric views when more than one is
configured. The preset catalog can be extended in `config.yaml`: a
`metrics.views` section adds named per-type views, and `metrics.custom`
declares free-standing CloudWatch views (literal dimensions, not tied to a
row) that open with `:metrics <name>` from the command palette — bare
`:metrics` lists the configured names. See
[`docs/CONFIGURATION.md`](docs/CONFIGURATION.md).
```

### 8. Event-history tables now support column picking

**README:334–355** (Logs and CloudTrail) doesn't mention that `c` opens a
pane-local column picker on the trail-shaped tables — the `H` history pane
and the `:changes` feed (`internal/app/streams/screen_columns.go`,
`screen_pane.go:381`). Add one sentence after the `[`/`]` sentence:

```markdown
On the CloudTrail tables (`H` and `:changes`), `c` opens a column picker for
the event columns, just like the resource table.
```

### 9. Related-reference jump: secondary keys now resolve

**README:16–17 and 143–146** predate the list-scan fallback
(`cmd/a1s/screen_related_scan.go`): a reference whose value is a true
secondary key (e.g. a security-group `GroupId`) is resolved on `enter` by a
bounded, cancellable list-scan of the target type in the source row's origin
scope (status shows "searching <type>… (page N)"; hard 20-page cap). Add to
the First Run related paragraph (and/or the capabilities bullet):

```markdown
References that use a secondary key (one that is not the target type's
primary identifier) are resolved on demand: a bounded, cancellable scan of
the target type finds the matching resource before the peek opens.
```

### 10. Smaller wording inaccuracies

- **README:120** — "Use arrows or `h`/`j`/`k`/`l` to move through rows":
  `h`/`l` pan columns; `j`/`k` move rows. Reword: "Move with the arrows or
  `j`/`k`; `h`/`l` pan wide tables horizontally."
- **README:132** — "Press `ctrl+s` to save or export" is vague. It opens the
  JSONL export form (path + shown-columns vs all-properties mode,
  `internal/app/mutate/screen_save_export.go`). Reword: "Press `ctrl+s` to
  export the table to JSONL (visible columns or full properties)."
- **README:248–249** — "the same produce hotkey used for Kinesis, SNS, and
  Step Functions" is incomplete: `+` is unified across Kinesis, SQS, SNS,
  Step Functions, S3, and DynamoDB (`internal/app/keys/keys.go:56–63`).
  Better: delete the parenthetical entirely and rely on the Conventions
  table proposed below.
- **README:30–31** — the service-surfaces capability bullet omits SNS
  publish, Step Functions executions, Secrets reveal, and ECS exec. Extend:
  "…S3 object browser, DynamoDB query-first viewer, Kinesis shard tailer,
  SQS poll modal, SNS publish, Step Functions executions, Secrets Manager
  reveal, ECS exec, Lambda invoke, SSM sessions."

---

## P0 — Public-readiness violations

### 11. Internal tooling leaks in the Development section

The standing rule: no VHS / testworld / mock / bombadil / goldens in the
README. Two violations:

- **README:468** — `npm run test:bombadil:types`
- **README:472–473** — "golden tests, Bombadil terminal tests, and live AWS
  smoke testing"

Replace the whole Development section with:

```markdown
## Development

```bash
go build -o ./a1s ./cmd/a1s
go test ./...
```

See [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md) for the full maintainer
workflow and [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) for design notes.
```

### 12. Install section promises releases that don't exist yet

**README:61–76.** There are no git tags and no GitHub Releases. The
goreleaser config has Homebrew/Scoop/WinGet publishers wired
(`.goreleaser.yaml:47–83`) but nothing has been published. Until the first
tag, lead with the truth:

```markdown
## Install

Pre-release: build from source with Go 1.26+.

```bash
go install github.com/chucklehead-dev/a1s/cmd/a1s@latest
```

Tagged releases will ship archives for Linux (amd64/arm64), macOS (arm64),
and Windows (amd64/arm64) on GitHub Releases, plus Homebrew, Scoop, and
WinGet packages.
```

At first release, flip this to lead with the package managers. (Verify
`go install` works against the public module path before publishing the
text; otherwise keep the `go build` form.)

---

## P1 — Missing features (shipped, undocumented)

13. **Row marking keys.** The README says "bulk-delete via marked rows",
    "Press `T` over marked rows…", and the browse GIF caption says "Row
    marks" — but never documents `space` (mark), `ctrl+space` (range mark),
    `ctrl+\` (clear marks) (`keys.go:355–394`). Add one First Run bullet:
    "Press `space` to mark rows (`ctrl+space` marks a range, `ctrl+\` clears
    marks); bulk actions like delete and tagging operate on marked rows."
14. **Picker filtering.** `/` opens a live filter inside the SSO role picker
    and the region-scope creation pickers, with the same
    substring/`re:`/`~`/`!` grammar as the table filter
    (`internal/app/contexts/picker_filter.go`). One sentence in First Run
    (scope creation) and/or SSO Credentials.
15. **Grouped listing errors (`E`).** Multi-region/group browses collect
    per-scope listing failures behind `E` (`keys.go:26`, help: "group browse
    listing failures"). One bullet in First Run.
16. **`ctrl+r` refresh** — never mentioned. Add to the First Run bullet list.
17. **Keybinding rebinding** is only discoverable via CONFIGURATION.md. One
    sentence under Configuration: "Most hotkeys are rebindable via a
    `keybindings:` section — see the configuration reference."

## P1 — Add a "Conventions" (universal verbs) table

The unified-verb scheme is the README's best-kept secret and currently
explained twice, partially (Kinesis README:222–223, SQS README:248–249).
Add a short section after First Run and delete both per-service notes:

```markdown
## Conventions

The same verbs work everywhere they make sense:

| Key | Verb | Where |
|-----|------|-------|
| `enter` | Drill into the type's primary surface | S3 objects, DynamoDB viewer, Kinesis shards, SFN executions, Secrets reveal |
| `+` | Create / produce / publish | Resource create, Kinesis record, SQS message, SNS publish, SFN execution, S3 object, DynamoDB item |
| `ctrl+s` | Save / export to a file | Table export (JSONL), S3 object download, SQS message body, Kinesis record body, DynamoDB item JSON |
| `U` | Produce / upload from a file | S3 upload, SQS message, Kinesis record, DynamoDB item |
| `/` | Filter the current table or picker | Resource table, S3 browser, pickers, YAML search |
| `[` / `]` | Widen / narrow the time range | Logs, CloudTrail, metrics |
| `esc` | Back / close one level | Everywhere |

All mutating verbs are blocked in read-only mode.
```

This also lets every service section's "blocked in read-only mode" footer
shrink or disappear.

---

## P2 — Structure and audience

The bones are good: pitch → install → first run → depth is the right shape,
the per-service hotkey tables are the k9s-audience selling point, and at
~480 lines the length is defensible. Three structural fixes:

18. **No hero visual.** The first image is `scopes.gif` at line 114 —
    credential setup, the least exciting feature. A first-time reader gets
    no "see it" moment in the 10-second window. Move `browse.gif` (or a new
    hero tape: scope switch → browse → drill → metrics) directly under the
    intro sentence, before Capabilities.
19. **Sharpen the one-liner.** "a terminal UI for browsing AWS resources
    through the CloudControl API" undersells writing, streaming, and
    sessions, and leads with the API instead of the user. Suggest:

    ```markdown
    `a1s` is a k9s-style terminal UI for AWS: browse, edit, and observe
    resources across accounts and regions, powered by the CloudControl API.
    ```
20. **Reorder the back half.** Service-Specific Features (200 lines) lands
    before the generic capabilities it builds on. Proposed section order:

    1. Title + pitch + disclaimer + hero GIF
    2. Highlights (current Capabilities, trimmed)
    3. Install (honest pre-release version)
    4. First Run (fold Requirements in as a short "Credentials and
       permissions" paragraph; add marks/refresh/errors bullets)
    5. Conventions (new, above)
    6. Views (columns, sort, tags — currently stranded at line 357)
    7. Writing Resources
    8. Observability: Logs, CloudTrail, change watch, Metrics (merge the
       current two sections; `:changes` and metrics belong together)
    9. Service-Specific Features (S3 … EC2/SSM, unchanged order)
    10. Read-Only Mode
    11. Theming
    12. Resource Type Aliases (updated per finding 5)
    13. SSO Credentials
    14. Configuration
    15. Development (3 lines)
    16. License

    The Contents ToC can then list only top-level sections — GitHub renders
    its own outline, so the 12 sub-entries (lines 39–50) are noise.

**Parallelism of the service sections** is otherwise good: every section is
"how to enter, what it does, key table, read-only note, GIF where one
exists". SNS / Step Functions / Secrets / ECS are thinner than S3 / DynamoDB
/ Kinesis / SQS, which honestly mirrors the feature depth — no change needed
beyond findings 2–6, but each of the four thin sections deserves a GIF
(below) to keep the rhythm.

---

## Demo content gaps

In flight (concurrent tapes pass — wire into the README when they land):
alias editing, events column picking, SQS save/from-file, picker filters.

Still missing after those land, in priority order:

1. **Hero GIF** — the top-of-README montage (finding 18). Highest leverage
   demo asset in the repo.
2. **DynamoDB re-record** — `dynamodb.gif` predates the scan-key move and
   save/from-file; it now demonstrates wrong keys. (The auto re-record
   workflow should catch this; verify the tape exercises `shift+s`.)
3. **Metrics custom views** — `metrics.gif` shows only the preset grid; a
   short `:metrics <name>` + `tab` view-cycling clip sells the config depth.
4. **SNS publish** — no tape at all; form → editor → confirm is a 10-second
   clip.
5. **Step Functions** — executions stream + `+` start execution; no tape.
6. **Secrets reveal** — confirm gate + masked render; no tape; safe to
   record (values masked).
7. **`:changes` feed + staleness dots** — the change-watch badge is a
   headline capability (README:28–29) with no dedicated visual;
   `streams.gif` covers logs/trail only.
8. **Read-only mode** — a single screenshot of the `[RO]` header next to a
   blocked action toast; cheap and reassuring for prod-minded readers.
9. **Related list-scan** — `related.gif` predates secondary-key resolution;
   worth a re-record showing the "searching <type>… (page N)" status.
10. **`types` command** — once merged; placeholder, do not document before
    it ships.

Skip: ECS exec and SSM sessions (interactive PTY hand-off doesn't record
well headlessly; the text is sufficient).

---

## Remove / condense candidates

- **Requirements section (README:78–87)** → fold into First Run as two
  sentences. It's all context, no action.
- **Contents sub-entries (README:39–50)** → drop; keep top-level only.
- **Per-section "blocked in read-only mode" footers** → mostly absorbed by
  the Conventions table; keep only where the nuance differs (SQS poll
  allowed read-only, consume/produce/redrive blocked).
- **Development section** → see finding 11; from 12 lines to 5.
- **SQS DLQ warning (README:233–237)** — keep. It is the single best
  paragraph in the file: a real operational footgun documented honestly.
  Tighten by a clause at most.

## Do-not-do list

- **Do not remove the AI-generated / use-at-your-own-peril disclaimer.**
  Pre-1.0 honesty is part of the trust story; reposition under the title if
  desired, but keep it.
- **Do not move the per-service hotkey tables to docs/.** They are the
  k9s-audience conversion moment; the README is the right home.
- **Do not document keys from memory in the implementation pass.** Every
  table row must trace to `keys.Default()`, a `SurfaceHelpRows` export, or
  the `serviceActions` registry. Consider an invisible HTML comment atop
  each key table naming its source-of-truth file to slow future drift.
- **Do not promise Homebrew/Scoop/WinGet as present-tense installs** until
  the first tagged release has actually published the manifests.
- **Do not add internal tooling back** (VHS, testworld, bombadil, goldens,
  the mock) in any form, including badge links to internal workflows.
- **Do not split the README into a docs-site stub.** At this size, one
  scrollable page with a trimmed ToC outperforms a hub-and-spoke layout for
  a CLI tool's GitHub landing page.
