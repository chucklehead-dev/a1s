# Inter-Resource Reference Catalog Pipeline (vendored from a2s)

This directory vendors the generator pipeline that produced the embedded
relationship catalog in `internal/refs/catalog.json`, plus the resolved JSON
outputs it was generated from (`data/`). The pipeline itself ran in the
sibling `a2s` scratch repo against the same 1,591 CloudFormation schemas
vendored in this repo's `cfn_schemas/`.

## Verdict

**Usable for navigation hints; not authoritative.** The pipeline is a
well-constructed heuristic+LLM funnel with an adversarial verification pass,
and its output (4,488 in-corpus references across 1,202 source types) is
clean enough for a "jump to related resource" UI where a wrong entry costs
one failed fetch, visibly surfaced. It is NOT clean enough for anything that
acts on relationships automatically (dependency graphs, cascading
operations). Treat every entry as a hint with a confidence between 0.4 and
1.0 — only the 25 `relationshipRef` entries are machine-derived from AWS's
own annotations, and even one of those is wrong upstream (see Known Defects).

## What the pipeline does

1. `download_cfn_schemas.sh` — fetches every published CloudFormation type
   description (`aws cloudformation describe-type`) into one JSON per type.
2. `extract_candidates.py` — walks every schema (root `properties` +
   `definitions`, resolving `$ref`, arrays-of-scalars captured as the array
   property itself) and buckets leaf properties into: authoritative
   `relationshipRef` annotations (25 across 13 types), candidate reference
   properties (name suffix `Id/Arn/Name/Ref`, ARN format/pattern,
   description phrasing), and root self-identifiers (excluded). Also emits
   `type_registry.json` (the 1,590-type corpus) and the final-segment index.
3. `resolve.py` — deterministic resolution: exact final-segment match
   (`SubnetIds` → `AWS::EC2::Subnet`, conf 0.9), same-service affinity for
   multi-matches (conf 0.75), a curated alias table (`RoleArn` →
   `AWS::IAM::Role`, conf 0.7). Non-matches bucket into ambiguous /
   suffix-candidate / unmatched.
4. `make_batches.py` — packs the uncertain buckets into batch files for LLM
   agents.
5. `resolve2_wf.js` / `verify2_wf.js` — agent-team prompts (the second-pass
   variants; first-pass scripts were equivalent). `resolve` classifies
   ambiguous/unmatched candidates (resource_ref / self / intra_document /
   external / unknown) with skeptical instructions; `verify` adversarially
   audits every heuristic mapping (confirm / correct / reject) with explicit
   false-friend examples.
6. `merge.py` — joins auto-resolved + verify verdicts + LLM classifications
   into `reference_catalog*.json`, restricting `_in_registry` to targets
   that exist in the corpus, and emits the stats report
   (`data/reference_catalog.md`).

## What holds up

- **Verification coverage is complete.** Every heuristic mapping was
  LLM-verified (the second verify pass was exhaustive: no `auto(...)`
  unverified survivors except the 25 authoritative `relationshipRef`s).
  All 115 resolve, 87 verify, and 39 scan batch outputs are present and
  parse; input/output entry counts match (±2 duplicate results, harmless).
- **The verify pass demonstrably caught real errors**: the self-identifier
  `RestApi./properties/RestApiId → RestApi` (segment-unique, conf 0.9) was
  rejected; 24 segment-unique mappings were corrected to different types.
- **Surviving self-loops (63) are mostly legitimate** (`ParentId` on
  `ApiGateway::Resource`, `CloudFormation::Stack.RootId`,
  `DataReplicationPrimaryBrokerArn`), not extraction bugs.
- The skeptical prompt design (reject-by-default, named false-friend
  examples, path-context heuristics) matches what I would have written.

## Correctness risks

- **~46% of entries are single-judge LLM output** (`llm-resolve` 1,787 +
  `llm-scan` 284 of 4,488) with no second opinion and no schema validation
  of agent JSON beyond parseability. The confidence field is the agent's
  self-report; ~90 entries sit below 0.7 and 3 at 0.4. Nothing downstream
  currently filters on confidence.
- **The verify pass is also single-judge.** A wrong `reject` silently drops
  a real reference; there is no recall measurement. Precision was clearly
  prioritized over recall, which is the right trade for a jump UI.
- **No file in the pipeline carries the target type's primary identifier.**
  `reference_catalog_in_registry.json` / `resolved_auto.json` map
  source-path → target type only; `type_registry.json` is a bare type list;
  only `relationship_refs.json` (25 entries) has an authoritative
  `targetPath`. The jumpable check therefore needs a join against the
  schemas' `primaryIdentifier` — that is what `genasset/` adds (see below).
- **Identifier-kind is inferred for the other 4,463 entries.** A property
  named `...Arn` referencing a type whose primary identifier is
  `/properties/RoleName` is NOT fetchable by that raw value. `genasset`
  infers the value kind from the leaf-name suffix (`Arn`/`Id`/`Name`) and
  marks an entry jumpable only when it matches the target's
  primary-identifier leaf kind — or when the ARN derivation recipe (next
  section) applies. This is conservative and still wrong in both directions
  for the usual AWS irregularities (`KmsKeyId` properties that legally hold
  ARNs or aliases, sg-id-valued `/properties/Id` identifiers annotated as
  `GroupId`). A failed jump surfaces as a fetch error; a false "secondary
  key" merely hides a jump.
- **Schema-walk blind spots**: `patternProperties` / map-valued properties
  are not descended into; `oneOf`/`anyOf` branches are walked but carry no
  branch qualifier; descriptions were truncated at 600 chars before the LLM
  saw them.

## ARN derivation recipe (`arn-final-segment`)

Many ARN-valued references EMBED the target's primary identifier, so
`genasset` grants a per-reference derivation recipe where that embedding is
provable, making the entry jumpable-with-derivation (806 entries on top of
the 2,132 directly-jumpable ones). The recipe is granted only when ALL of:

1. the source property's leaf name is ARN-shaped (`Arn`/`Arns` suffix);
2. the target's primary identifier is a SINGLE property whose leaf is
   Name/Id-shaped and not URL-shaped (this excludes e.g. `SQS::Queue`'s
   `QueueUrl` and every compound identifier);
3. the target type is on the curated `arnDerivableTargets` allowlist in
   `genasset/main.go`: types whose published ARN format provably carries
   the primary identifier as the FINAL RESOURCE SEGMENT — the substring
   after the last `/` or `:` of the ARN's resource part — each verified
   manually against the AWS ARN documentation.

Path handling decision: IAM ARNs are `type/path/name`
(`arn:aws:iam::1:role/service-role/Admin`), and the IAM primary identifiers
(`RoleName`, `UserName`, …) EXCLUDE the path — taking the final segment
strips path components, which is exactly right.

Deliberately NOT allowlisted (such references stay secondary keys):

- `Lambda::Function` — qualified ARNs (`function:name:alias`) would derive
  the qualifier, not the function name.
- `Logs::LogGroup`, `ECR::Repository`, `IoT::Thing`, `Events::EventBus` —
  their identifiers may legally contain `/` or `:` (log-group paths, repo
  namespaces, thing-name colons, partner bus names), which the
  final-segment cut would mangle.
- `SecretsManager::Secret`, `CertificateManager::Certificate` — their
  Id-named primary identifier IS the full ARN; deriving a segment would
  corrupt a value that is fetchable as-is. (A known false-negative class:
  an ARN-valued primary identifier named `Id` defeats the leaf-kind match
  too; fixing it needs the same per-type evidence as the allowlist.)
- Anything not individually verified — when unsure, non-jumpable.

At runtime the recipe is applied per VALUE during extraction
(`internal/refs.Extract` → `DeriveIdentifier`): a well-formed `arn:` value
(all six ARN fields, non-empty final segment) yields a jumpable row showing
the DERIVED identifier — the value the peek fetches; anything else keeps
the raw value and is demoted to a secondary key. Derivation never runs for
entries without the recipe.
- **Staleness**: the catalog is a snapshot of the 2026-06-02 schema corpus.
  New types/properties are invisible until the pipeline is re-run.
- `merge.py`'s output-completeness check computes the expected verify-file
  set from the count of files present, so a missing trailing batch file
  cannot be detected by that check alone (it was independently confirmed
  complete here).

## Known defects found during review

- `AWS::Redshift::Cluster.VpcSecurityGroupIds` carries an upstream AWS
  `relationshipRef` to `AWS::EC2::VPC /properties/VpcId` — the values are
  security-group ids, not VPC ids. The annotation is verbatim in AWS's
  published schema; the catalog (and the embedded asset, which trusts
  authoritative entries) reproduces it. Jumping it fails with a visible
  CloudControl error.
- `KinesisFirehose` `SecurityGroupIds` entries annotate
  `targetPath: /properties/GroupId` while the CloudControl primary
  identifier of `AWS::EC2::SecurityGroup` is `/properties/Id`; the values
  would in fact fetch, but under the literal primary-identifier rule those
  render as "(secondary key)". False negative, accepted for v1.

## What needs work before deeper reliance

- Re-run the pipeline against a fresh schema corpus and diff (staleness).
- Add a confidence floor (or surface confidence in the UI) before using
  low-confidence entries for anything beyond a hint.
- A second verification pass with a different judge (or spot-check sampling
  against live data) to measure reject-recall.
- Validate agent output files against a JSON schema during merge.
- Descend `patternProperties`; carry full descriptions to the judge.

## Files

- `download_cfn_schemas.sh`, `extract_candidates.py`, `resolve.py`,
  `make_batches.py`, `merge.py`, `resolve2_wf.js`, `verify2_wf.js` —
  the pipeline, vendored verbatim from `a2s` (paths inside still point at
  `/home/chuck/src/a2s`; they document the run, they are not wired to run
  here).
- `data/reference_catalog_in_registry.json` — the resolved catalog this
  repo embeds: `{sourceType: {propertyPath: targetType}}`, restricted to
  in-corpus targets (4,488 entries). Chosen over `reference_catalog.json`
  (includes 63 out-of-corpus targets CloudControl cannot fetch) and over
  `reference_catalog_detailed.json` (1.1 MB; the extra provenance fields are
  not needed at runtime).
- `data/relationship_refs.json` — the 25 authoritative `relationshipRef`
  annotations with `targetPath`, the only ground-truth identifier-path
  source.
- `data/reference_catalog.md` — the generator's own stats report.
- `genasset/` — the committed generator that joins the two data files with
  `cfn_schemas/*` `primaryIdentifier`s into `internal/refs/catalog.json`,
  computing the per-entry `jumpable` flag. Re-run with:
  `go run ./tools/refs/genasset` (from the repo root).
