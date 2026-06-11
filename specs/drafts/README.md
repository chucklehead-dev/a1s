# Service Wave — Allium Spec Drafts

These are **drafts** for the service wave (S3, Kinesis, SQS, DynamoDB, EKS).
They are **not** part of `specs/a1s.allium` and do not modify it. Each file is
marked `-- DRAFT: service wave` at the top.

## Files

- `s3-browser.allium` — S3 prefix-aware object browser (drill-down, view,
  export, new/upload, presigned URL, delete-marked).
- `kinesis-tailer.allium` — Kinesis shard tailer (poll-based, no fan-out;
  feeds the stream pane).
- `sqs-polling.allium` — SQS bounded polling with explicit peek-vs-consume
  semantics; send + DLQ redrive.
- `dynamodb-viewer.allium` — DynamoDB query-first viewer/editor; scan fallback
  with cost warning; item edit/create.
- `eks-handoff.allium` — EKS temp-kubeconfig + k9s ExecProcess handoff.

## Spec-module decision (why per-service, self-contained files)

See `docs/recommendations/service-wave-design.md` §7. Summary, grounded in
tested `allium` 3.2.3 behaviour:

- `use "path"` is valid grammar and establishes check-set membership (the
  `allium.use.unresolvedPath` warning clears when both files are in the set),
  **but it does not import symbols cross-file** — a type declared only in the
  `use`-target still errors as "not declared locally or imported." The
  named-import forms (`use … as`, `use { X } from …`, `exposing`) are not valid
  grammar in this version.
- Therefore each draft is **self-contained**: it re-declares only the handful of
  external entities it references (`Operator`, `RegionScope`, the service's
  resource entity, …), clearly marked as mirroring `a1s.allium`. When a future
  allium adds symbol import, the drafts collapse into a `use "a1s.allium"` base
  by deleting those re-declarations (clarification C-4).

## Validating

```bash
# one file
allium check specs/drafts/s3-browser.allium

# the whole drafts directory (recursive)
allium check specs/drafts
```

Each draft checks with **zero errors**. The remaining warnings are exactly the
classes `specs/a1s.allium` itself carries: `externalEntity.missingSourceHint`
(no governing import, expected for self-contained drafts), `field.unused`, and
`definition.unused`. These are advisory, not failures.

## Style conventions followed (matching a1s.allium)

- Initial entity status is set via `Entity.created(... status: X)` — the
  analyzer counts `.created()` as a status assignment, so statuses stay
  reachable (a bare `exists Entity{...}` does not and trips
  `status.unreachableValue`).
- Each rule `when:` trigger is `provides:`d by a surface (or emitted by another
  rule), so no `rule.unreachableTrigger` warnings.
- One request entity per service with an `operation` enum (mirroring
  `MutationRequest`), so untyped `request` rule parameters disambiguate to a
  single entity rather than colliding across two same-shaped status entities.
- `@invariant`/`@guidance`/`@guarantee` annotations carry the prose; contracts
  declare the external API boundary with `demands` on the integration surface.
- Read-only gating is modeled as a `requires: not <scope>.read_only` on write
  rules plus a `*RespectReadOnly` invariant.
