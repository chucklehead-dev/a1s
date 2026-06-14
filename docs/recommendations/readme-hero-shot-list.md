# README Hero GIF Shot List - 2026-06-13

This is the planned recording map for the README hero and adjacent demo GIFs.
It targets the opt-in ingest story world added in
`internal/testworld/demoworld.go` and launched with
`tests/vhs/start-demo-world.sh --demo-story ingest`.

## Status

Validated as a script target before writing or revising VHS tapes. The story
world has unit coverage for the policy-update/invoke state transition and
integration-tier model coverage for the read-only startup, alarm peek, S3 root
listing, Lambda metrics/logs, and read-only invoke guard. The first chapter
tapes now cover read-only triage, admin repair/invoke, and final S3
processed-object verification.

## Story Setup

Start the ingest story world:

```bash
tests/vhs/start-demo-world.sh --demo-story ingest
source tests/vhs/.demo-env.sh
```

Use the existing `a1s_demo` helper to launch the same world in read-only or
admin mode:

```bash
a1s_demo --readonly
a1s_demo --readonly=false
```

Stable story fixtures:

- Scopes: `dev-ro`, `dev-admin`.
- S3 bucket: `customer-ingest-dev`.
- S3 input object: `incoming/order-042.json`.
- S3 output object: `processed/order-042.json`.
- Lambda function: `s3-processor-dev`.
- IAM policy resource: `s3-processed-write-policy`.
- Alarm: `lambda-s3-processor-errors`.
- Useful aliases: `buckets`, `lambda`, `policies`, `execution-policy`.

The story driver seeds a `processed/` folder marker so the S3 browser can show
the empty output prefix before the fix. It keeps `processed/` empty until the
policy is updated to include `s3:PutObject` and `s3-processor-dev` is invoked.
After that invoke, the mock adds `processed/order-042.json` and appends a
success log event.

## Hero Montage

Goal: a 20-30 second first-viewport GIF that sells a1s as an incident
investigation and repair tool, not just a resource browser.

Recording shape:

1. Launch read-only:

   ```bash
   source tests/vhs/.demo-env.sh && a1s_demo --readonly
   ```

2. Open `:alarms`; show `lambda-s3-processor-errors` in ALARM state.
3. Peek the alarm detail briefly so the viewer sees this is an active incident.
4. Switch with `:buckets`; filter or move to `customer-ingest-dev`.
5. Press `enter` to open the S3 browser.
6. Drill into `incoming/`; show `order-042.json`.
7. Back to root, drill into `processed/`; show it is empty.
8. Switch with `:lambda`; filter `/s3-p`; show `s3-processor-dev`.
9. Press `M`; show the Lambda metrics pane with the Errors chart visible.
10. Press `l`; show the log line with `AccessDenied: s3:PutObject`.
11. Press `i` or `e` while still read-only; show the `[RO]` header and blocked
    read-only status notice.
12. Cut or restart into admin mode:

    ```bash
    source tests/vhs/.demo-env.sh && a1s_demo --readonly=false
    ```

13. Switch to `:execution-policy dev-admin`; open
    `s3-processed-write-policy` detail.
14. Press `e`, add `s3:PutObject`, save, and confirm the diff.
15. Switch to `:lambda dev-admin`, filter `/s3-p`, invoke
    `s3-processor-dev` with an S3 payload for `incoming/order-042.json`, and
    confirm success.
16. Cut or restart read-only again:

    ```bash
    source tests/vhs/.demo-env.sh && a1s_demo --readonly
    ```

17. Switch to `:buckets`, open `customer-ingest-dev`, drill into `processed/`,
    and show `order-042.json`.

Editing guidance:

- The hero should be a montage, not a literal uninterrupted session. Use short
  pauses only on frames that prove the story: ALARM, empty `processed/`,
  `AccessDenied`, read-only block, policy diff, success result, processed object.
- Avoid long editor time in the hero. If the policy edit is too slow, use a
  chapter GIF for the full edit and keep the hero on the confirmation/diff
  frame.
- Keep command palette text visible long enough to teach aliases without making
  the clip feel like typing practice.
- At narrow terminal widths, the alarm-event table can truncate long alarm
  names. Pause on the summary row and the opened detail instead of depending on
  the full alarm name fitting in the table.

## Chapter GIFs

These should use the same story world and appear near the README prose they
support. They can be longer and more literal than the hero.

### Alarm Triage

README target: CloudWatch alarms TODO near the Observability section.

Scenario:

1. Launch `a1s_demo --readonly`.
2. Show `▲ N alarms` in the header.
3. Run `:alarms`.
4. Select `lambda-s3-processor-errors`.
5. Press `enter` to peek the event detail.
6. Close back to the resource list.

Shows: alarm badge, `:alarms`, state-transition pane, peek detail.

Validated note: the event-stream row text includes
`Alarm updated from OK to ALARM`, and the detail view exposes `oldState` and
`newState`.

### S3 Before/After

README target: S3 service section and hero support.

Scenario:

1. Launch `a1s_demo --readonly`.
2. Run `:buckets`.
3. Open `customer-ingest-dev`.
4. Drill into `incoming/`; show `order-042.json`.
5. Drill into `processed/`; show empty before the fix.
6. After the admin/invoke chapter has run against the same mock process, reopen
   `processed/`; show `order-042.json`.

Shows: aliases, S3 object browser, prefix drill, incident before/after.

Validated note: the root bucket listing shows `incoming/` and `processed/`
before the fix. The `processed/` marker keeps the folder visible while the
output object is absent.

### Lambda Metrics And Logs

README target: Metrics and Logs sections.

Scenario:

1. Launch `a1s_demo --readonly`.
2. Run `:lambda`.
3. Filter `/s3-p`.
4. Open `M` metrics for `s3-processor-dev`.
5. Close metrics and press `l`.
6. Pause on `AccessDenied: s3:PutObject`.

Shows: resource filter, metrics pane, log pane, operator diagnosis loop.

Validated note: the logs pane title is
`logs(/aws/lambda/s3-processor-dev)`, and the metrics pane shows `Errors`.

### Read-Only Guard

README target: Read-Only Mode TODO.

Scenario:

1. Launch `a1s_demo --readonly`.
2. Show `[RO]` in the header.
3. On `s3-processor-dev` or `s3-processed-write-policy`, press a mutating key
   such as `e` or `i`.
4. Pause on the read-only status notice.

Shows: production-minded safety behavior in one short, reassuring clip.

### Policy Edit

README target: Writing Resources and hero support.

Scenario:

1. Launch `a1s_demo --readonly=false`.
2. Run `:execution-policy dev-admin`.
3. Open `s3-processed-write-policy`.
4. Press `e`.
5. In `$EDITOR`, add `s3:PutObject` beside `s3:GetObject`.
6. Save and confirm the diff.
7. Refresh or reopen detail and show both actions.

Shows: YAML edit, diff confirmation, CloudControl update, refreshed resource.

### Invoke And Verify

README target: Lambda Invoke and S3 sections.

Scenario:

1. Continue in admin mode after policy edit.
2. Run `:lambda dev-admin`; filter `/s3-p`.
3. Press `i`.
4. Enter payload:

   ```json
   {"bucket":"customer-ingest-dev","key":"incoming/order-042.json"}
   ```

5. Confirm invoke and pause on the success result/log tail.
6. Relaunch or switch back to read-only.
7. Run `:buckets`; open `customer-ingest-dev`; drill into `processed/`.
8. Show `order-042.json`.

Shows: manual recovery action and visible end-state verification.

## Recording Constraints

- Use `tests/vhs/start-demo-world.sh --demo-story ingest` for all story tapes.
- Record story tapes in dependency order if they share one mock process:
  alarm/S3-before/Lambda-diagnosis/read-only first, policy edit next, invoke
  last, S3-after after invoke.
- If a tape must be standalone, put its required setup in a hidden `Hide` block
  instead of depending on a previous tape's mutation.
- Keep the normal `demo` profile tapes unchanged. Story tapes should opt in via
  `--demo-story ingest` and should not run in the existing `record-all.sh`
  sequence until they are stable.
- Avoid real account IDs, org names, URLs, or credentials. The current story
  fixtures use mock account `111111111111` and demo-safe names only.

## Open Questions

- Whether the hero should show `:alarms` or only the header badge. Showing the
  pane is clearer; skipping it makes the hero faster.
- Whether to include the full policy edit in the hero. The safer default is to
  show only the diff confirmation in the hero and put the full edit in the
  policy chapter.
- Whether to use true related-resource navigation from Lambda to policy. The
  current story uses alias navigation (`:execution-policy`) because the generic
  relation catalog does not expose a clean Lambda -> policy path.

## Verification

This shot list is based on:

- `README.md` demo TODOs.
- `tests/vhs/README.md` recording workflow.
- `internal/testworld/demoworld.go` story fixtures and state transition.
- `internal/testworld/demoworld_test.go` coverage for policy update -> Lambda
  invoke -> processed S3 object.
- `cmd/a1s/vt_demo_story_test.go` integration coverage for read-only startup,
  alarm event detail, S3 root folder visibility, Lambda metrics/logs, and the
  read-only invoke guard.

Validated commands:

```bash
go test ./internal/testworld -run TestIngestDemoStoryProducesProcessedObjectAfterPolicyFix -count=1
go test -tags integration ./cmd/a1s -run 'TestIntegration_IngestDemoStory' -count=1
```

Manual VHS rendering is still pending.
