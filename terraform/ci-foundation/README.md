# CI Foundation

Account-level plumbing for live CI testing: the single GitHub OIDC provider,
the two pipeline roles (terraform lane A, test lane B), per-account
provisioner/poweruser/readonly roles with permissions boundaries, the
Terraform state bucket, per-account budgets, and the OU SCPs.

Nothing account-specific is committed to this repo — no account IDs, OU ID,
ARNs, region choices, or emails, not even as defaults or placeholders. CI
feeds values from GitHub Actions variables/secrets as `TF_VAR_*`; local
admin runs use `TF_VAR_*` env or a gitignored `*.auto.tfvars` file
(`terraform/.gitignore` covers `*.auto.tfvars` and `terraform.tfvars`).

## Topology

Five accounts: one CENTRAL account (`central_account_id`) plus four TARGET
accounts (`account_ids`). The central account hosts the OIDC provider, the
two lane roles, and the state bucket — nothing else; it is not a fixture
host. The targets sit in the `ci-sandbox` OU; the central account lives
OUTSIDE that OU (see SCP assumption below).

```
GitHub Actions (OIDC, sub-pinned to var.github_org/var.github_repo)
        │ AssumeRoleWithWebIdentity     CENTRAL account (central_account_id)
        ▼                               — outside the ci-sandbox OU —
  a1s-ci-terraform (lane A) ──sts:AssumeRole──▶ a1s-ci-provisioner   (x4 target accounts)
  a1s-ci-live-tests (lane B) ─sts:AssumeRole──▶ a1s-ci-poweruser     (x4 target accounts)
                              └sts:AssumeRole──▶ a1s-ci-readonly      (x4 target accounts)
                                                — ci-sandbox OU, SCP-fenced —
```

Central → target is one role-chain hop: STS hard-caps those sessions at 1h,
and a1s's own config validation enforces the same 3600s ceiling on chained
`assumeRole` credentials. CI jobs run well under that.

SCP assumption: the `ci-sandbox` OU contains ONLY the four targets, so the
region/service allowlists never constrain the central account, and the
role-guard SCP does not reach central's `a1s-ci-terraform`/`a1s-ci-live-tests`
roles. Those are protected by IAM alone (bootstrap-role-only applies plus
exact OIDC sub pinning). To put the role guard on central too, pass its
account ID in the SCP stack's `protect_additional_target_ids` — only the
role-guard policy is attached there, never the allowlists.

## Stacks

- `.` — roles, boundaries, OIDC provider, state bucket, budgets. Applied by
  an admin via the bootstrap role (`OrganizationAccountAccessRole`); the SCPs
  intentionally prevent the CI lanes from modifying `a1s-ci-*` objects, so
  this stack can never self-apply from CI.
- `scps/` — OU service control policies. Applied by an admin from the org
  management account.

## GitHub Actions configuration (the complete list)

> **Relocated (2026-06-12):** the AWS-touching workflows (`terraform-ci.yml`,
> `bombadil-live.yml`, `cleanup.yml`) and the `A1S_CI_*` variables below live
> in the PRIVATE companion repo `chucklehead-dev/a1s-ci`, so their logs (which
> print ARNs embedding account IDs) are never public. The OIDC subjects trust
> only that repo. The public repo keeps a thin dispatcher
> (`live-ci-dispatch.yml`) authenticated by a shared GitHub App. See
> `ci-private/README.md` for the full topology. Workflow names in this table
> refer to the private repo's copies.

Repository **variables** (identifiers, not credentials — OIDC means no AWS
keys are stored anywhere):

| Variable                       | Consumed by                  | Value                                                  |
| ------------------------------ | ---------------------------- | ------------------------------------------------------ |
| `A1S_CI_TERRAFORM_ROLE_ARN`    | terraform-ci.yml (OIDC step) | `terraform_lane_role_arn` output                        |
| `A1S_CI_LIVE_ROLE_ARN`         | terraform-ci.yml (`TF_VAR_ci_principal_arns`), bombadil-live lane B | `test_lane_role_arn` output |
| `A1S_CI_REGION`                | terraform-ci.yml             | OIDC session + state backend region                     |
| `A1S_CI_TFSTATE_BUCKET`        | terraform-ci.yml             | `state_bucket` output                                   |
| `A1S_CI_ACCOUNT_IDS`           | terraform-ci.yml (`TF_VAR_fixture_account_ids`) | comma-separated four TARGET account IDs (never the central account; the workflow has no use for `central_account_id` — it reaches central only through the two role ARNs above) |
| `A1S_CI_FIXTURE_REGIONS`       | terraform-ci.yml (`TF_VAR_fixture_regions`) | comma-separated four regions; must satisfy the region-allowlist SCP |
| `A1S_CI_PROVISIONER_ROLE_ARNS` | terraform-ci.yml (`TF_VAR_terraform_role_arns`) | comma-separated `provisioner_role_arns` output |

Repository **secrets**:

| Secret                | Consumed by                                                  | Value                       |
| --------------------- | ------------------------------------------------------------ | --------------------------- |
| `A1S_CI_BUDGET_EMAIL` | admin applies of this stack only (`TF_VAR_budget_emails`); no workflow reads it today | budget notification address |

The workflow converts comma-separated variables to terraform list syntax and
exports them as `TF_VAR_*`; it never writes tfvars files and never
constructs ARNs or role names itself.

## Bootstrap order (manual, once)

Both stacks declare their `backend "s3"` block in `versions.tf`
(`terraform/ci-foundation/versions.tf` and
`terraform/ci-foundation/scps/versions.tf` — not `providers.tf`), pointed at
the state bucket this stack creates in step 3. Until that bucket exists, each
stack's first apply runs on LOCAL state with its backend block commented out,
then migrates (steps 2–4).

1. Create the central account, plus the `ci-sandbox` OU containing the four
   target accounts (the central account stays OUTSIDE the OU); note all five
   account IDs.
2. From the management account, apply `scps/` (guardrails before
   credentials). The state bucket does not exist yet, so comment the
   `backend "s3"` block out of `scps/versions.tf` first and apply on local
   state:
   ```bash
   export TF_VAR_ou_id='<ou-id>'
   export TF_VAR_allowed_regions='["<region-1>","<region-2>"]'
   # optional: extend the role guard to the central account
   # export TF_VAR_protect_additional_target_ids='["<central-acct>"]'
   terraform init && terraform apply   # backend block commented out, local state
   ```
3. Apply this stack with local state (comment the `backend "s3"` block out
   of `versions.tf` for the very first apply, or pre-create the bucket by
   hand). Values via env, or an `*.auto.tfvars` file — gitignored, never
   committed:
   ```bash
   export TF_VAR_central_account_id='<central-acct>'
   export TF_VAR_account_ids='["<target-1>","<target-2>","<target-3>","<target-4>"]'
   export TF_VAR_allowed_regions='["<region-1>","<region-2>"]'
   export TF_VAR_github_org='<github-org>'
   export TF_VAR_github_repo='<github-repo>'
   export TF_VAR_budget_emails='["<budget-email>"]'   # optional
   terraform init            # backend block commented out, local state
   terraform apply
   ```
4. Restore the `backend "s3"` block in `versions.tf` and migrate state into
   the bucket the apply just created:
   ```bash
   terraform init \
     -backend-config="bucket=<state_bucket output>" \
     -backend-config="region=<region-1>" \
     -migrate-state
   ```
   Then do the same for `scps/` (restore the block in `scps/versions.tf`,
   re-run `terraform init` there with the same `-backend-config` values and
   `-migrate-state`) so both states land in the bucket.
5. Set the GitHub repository variables/secrets from the table above using
   this stack's outputs.
6. Point `terraform/live-bombadil-fixtures` at the per-account provisioner
   roles (`A1S_CI_PROVISIONER_ROLE_ARNS` = `provisioner_role_arns` output)
   before enabling `.github/workflows/terraform-ci.yml`. The fixture stack's
   `permissions_boundary` and S3-backend wiring are already committed; its
   `backend "s3"` block likewise lives in its `versions.tf`, configured by
   the workflow via `-backend-config`.

## Conventions

- Everything this stack creates is named `a1s-ci-*`; the SCP role guard
  matches that prefix. Renaming requires changing both together.
- The provisioner may only manage resources named `a1s-*` (fixtures use
  `a1s-bombadil-*`), and any role it creates must carry the
  `a1s-ci-resource-boundary` permissions boundary.
- `allowed_regions` has no default and must be supplied identically to this
  stack and the SCP stack, and must cover every `fixture_regions` entry.
