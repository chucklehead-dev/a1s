# CI Foundation

Account-level plumbing for live CI testing: the single GitHub OIDC provider,
the two pipeline roles (terraform lane A, test lane B), per-account
provisioner/poweruser/readonly roles with permissions boundaries, the
Terraform state bucket, per-account budgets, and the OU SCPs.

Design rationale, gap analysis, and the bombadil-live.yml migration note live
in `docs/recommendations/live-ci-accounts.md`.

## Topology

```
GitHub Actions (OIDC, sub-pinned to chucklehead-dev/a1s)
        │ AssumeRoleWithWebIdentity        central account (account_ids[0])
        ▼
  a1s-ci-terraform (lane A) ──sts:AssumeRole──▶ a1s-ci-provisioner   (x4 accounts)
  a1s-ci-live-tests (lane B) ─sts:AssumeRole──▶ a1s-ci-poweruser     (x4 accounts)
                              └sts:AssumeRole──▶ a1s-ci-readonly      (x4 accounts)
```

Central → target is one role-chain hop: STS hard-caps those sessions at 1h,
and a1s's own config validation enforces the same 3600s ceiling on chained
`assumeRole` credentials. CI jobs run well under that.

## Stacks

- `.` — roles, boundaries, OIDC provider, state bucket, budgets. Applied by
  an admin via the bootstrap role (`OrganizationAccountAccessRole`); the SCPs
  intentionally prevent the CI lanes from modifying `a1s-ci-*` objects, so
  this stack can never self-apply from CI.
- `scps/` — OU service control policies. Applied by an admin from the org
  management account.

## Bootstrap order (manual, once)

1. Create the `ci-sandbox` OU and the four accounts; note the four account
   IDs. Index 0 of `account_ids` is the central account.
2. From the management account, apply `scps/` with `-var ou_id=ou-...`.
   (Do this first: the guardrails should exist before any credentials do.)
3. Apply this stack with local state (`terraform init` without backend
   config fails fast; bootstrap with `-backend=false` is not supported for
   apply, so comment the `backend "s3"` block out for the very first apply,
   or pre-create the bucket by hand):
   ```bash
   terraform init            # backend block commented out, local state
   terraform apply -var 'account_ids=["...","...","...","..."]'
   ```
4. Restore the backend block and migrate state into the bucket the apply
   just created:
   ```bash
   terraform init \
     -backend-config="bucket=a1s-ci-tfstate-<central-account-id>" \
     -backend-config="region=us-east-1" \
     -migrate-state
   ```
5. Set GitHub repository variables from the outputs:
   - `A1S_CI_TERRAFORM_ROLE_ARN` = `terraform_lane_role_arn`
   - `A1S_CI_LIVE_ROLE_ARN` = `test_lane_role_arn`
   - `A1S_CI_TFSTATE_BUCKET` = `state_bucket`
   - `A1S_CI_REGION` = the first allowed region
   - `A1S_CI_ACCOUNT_IDS` = comma-separated `account_ids`
6. Point `terraform/live-bombadil-fixtures` at the per-account provisioner
   roles (`terraform_role_arns` = `provisioner_role_arns` output) and add the
   `permissions_boundary`/backend patches described in the recommendations
   doc before enabling `.github/workflows/terraform-ci.yml`.

## Conventions

- Everything this stack creates is named `a1s-ci-*`; the SCP role guard
  matches that prefix. Renaming requires changing both together.
- The provisioner may only manage resources named `a1s-*` (fixtures use
  `a1s-bombadil-*`), and any role it creates must carry the
  `a1s-ci-resource-boundary` permissions boundary.
- Regions are `us-east-1`/`us-west-2` by default and must match between this
  stack's `allowed_regions` and the SCP stack's.
