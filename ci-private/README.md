# Private CI relocation (`chucklehead-dev/a1s-ci`)

Once `a1s` is **public**, its GitHub Actions logs are public too — and the
live `tofu`/bombadil runs print resource ARNs that embed account IDs, write
AWS config profiles with account IDs, and log assumed role ARNs. Masking is
not reliable for values that appear in `tofu plan` output (they come from
state, not from pre-registered secrets), and one leaked line is permanent
(public logs get cached and indexed).

So the AWS-touching CI runs in a **private companion repo** whose logs stay
private. The public `a1s` repo keeps only hermetic checks.

```
 PUBLIC  chucklehead-dev/a1s
   ├─ ci.yml, bombadil type-check, bombadil-swarm (sdk-mock)   ← hermetic, stay public
   └─ live-ci-dispatch.yml  ──repository_dispatch(sha)──┐      ← only public-side AWS piece
                                                        ▼
 PRIVATE chucklehead-dev/a1s-ci   (logs private)
   ├─ terraform-ci.yml   checkout a1s@sha → tofu plan/apply → commit status back
   ├─ bombadil-live.yml  checkout a1s@sha → build → live read-only run
   └─ cleanup.yml        scheduled tofu destroy of fixtures
```

**This directory (`ci-private/`) is staging.** Copy `ci-private/.github/` into
the root of the new private repo. Nothing here runs in the `a1s` repo (Actions
only reads `.github/workflows/` at the repo root).

> Reusable workflows do **not** work for this. `uses: priv/.github/workflows/x@main`
> runs in the **caller's** context, so the logs render in the public repo. Only
> a separately-triggered run (`repository_dispatch`) keeps logs private.

---

## What stays public vs moves private

| Workflow | AWS? | Disposition |
| --- | --- | --- |
| `ci.yml` (go test/lint/spec) | no | stays public |
| bombadil type-check (`ci.yml`) | no | stays public |
| `bombadil-swarm.yml` (sdk-mock) | no — hermetic | stays public |
| `terraform-ci.yml` | yes | → private (`a1s-ci`) |
| `bombadil-live.yml` | yes | → private (`a1s-ci`) |
| `cleanup.yml` | yes | → private (`a1s-ci`) |
| `live-ci-dispatch.yml` | no | NEW, public — forwards to private |

The in-repo AWS workflows **self-disable** when `A1S_CI_PRIVATE_REPO` is set
(each job is gated `if: vars.A1S_CI_PRIVATE_REPO == ''`), so the cutover is a
single variable flip and is reversible. The `terraform/` code itself stays in
the public repo — it carries no real IDs; only the *execution* moves.

---

## Repository variables

**Move** every `A1S_CI_*` variable from the public repo to the **private**
repo (they are read by the relocated workflows there now):

`A1S_CI_TERRAFORM_ROLE_ARN`, `A1S_CI_LIVE_ROLE_ARN`, `A1S_CI_REGION`,
`A1S_CI_TFSTATE_BUCKET`, `A1S_CI_ACCOUNT_IDS`, `A1S_CI_FIXTURE_REGIONS`,
`A1S_CI_PROVISIONER_ROLE_ARNS`, `A1S_CLEANUP_INTERVAL_HOURS`.

Optional private-repo var: `A1S_APP_REPO` (defaults to `chucklehead-dev/a1s`)
— the repo the private jobs check out.

In the **public** repo, set one variable to perform the cutover:

| Variable | Repo | Value |
| --- | --- | --- |
| `A1S_CI_PRIVATE_REPO` | public `a1s` | `chucklehead-dev/a1s-ci` |

(Leave it unset to keep running AWS CI in the public repo, e.g. while the repo
is still private.)

## Secrets / tokens

| Secret | Repo | Scope | Used by |
| --- | --- | --- | --- |
| `CI_DISPATCH_TOKEN` | public `a1s` | `actions: write` on `a1s-ci` | `live-ci-dispatch.yml` (POST repository_dispatch) |
| `A1S_REPO_TOKEN` | private `a1s-ci` | `contents: read` on `a1s` | private workflows' checkout. **Omit once `a1s` is public.** |
| `A1S_STATUS_TOKEN` | private `a1s-ci` | `statuses: write` on `a1s` | `app-status` action (commit status back). Optional — action no-ops if unset. |
| `A1S_CI_BUDGET_EMAIL` | (admin only) | — | ci-foundation budget applies, as before |

Use a **fine-grained PAT** scoped to exactly the two repos for a quick start,
or a **GitHub App** installed on both for short-lived tokens (preferred
long-term). The default `GITHUB_TOKEN` cannot reach another repo, which is why
these are explicit.

---

## OIDC repin (AWS trust)

The lane roles' trust policy currently pins the OIDC `sub` to
`repo:<org>/a1s:*` (see `terraform/ci-foundation/central.tf` —
`terraform_lane_subjects` / `test_lane_subjects`, derived from
`var.github_repo`). After relocation the OIDC token's `sub` is
`repo:<org>/a1s-ci:*`, so the trust must move to the private repo.

`ci-foundation` is admin-applied (the SCPs deny CI self-apply). Two ways:

- **Simple:** set `TF_VAR_github_repo=a1s-ci` and re-apply `ci-foundation`.
- **Zero-downtime (recommended during cutover):** set the override lists to
  trust BOTH repos, apply, cut over, then narrow:
  ```bash
  export TF_VAR_terraform_lane_subjects='[
    "repo:<org>/a1s:pull_request","repo:<org>/a1s:ref:refs/heads/main",
    "repo:<org>/a1s-ci:pull_request","repo:<org>/a1s-ci:ref:refs/heads/main"]'
  export TF_VAR_test_lane_subjects='[
    "repo:<org>/a1s:ref:refs/heads/main",
    "repo:<org>/a1s-ci:ref:refs/heads/main"]'
  # tofu apply ci-foundation ... then after cutover, drop the a1s subjects.
  ```

---

## Cutover order (no OIDC gap)

1. Create `chucklehead-dev/a1s-ci` (private). Copy `ci-private/.github/` into
   its root.
2. Set the `A1S_CI_*` variables + `A1S_REPO_TOKEN` (and optional
   `A1S_STATUS_TOKEN`) in `a1s-ci`.
3. Set `CI_DISPATCH_TOKEN` in the public `a1s` repo.
4. OIDC: add the `a1s-ci` subjects (dual-trust) and re-apply `ci-foundation`.
5. Smoke-test: in `a1s-ci`, run **OpenTofu (private)** via *workflow_dispatch*
   (`ref: main`, `mode: plan`). Confirm OIDC → plan succeeds with private logs.
6. **Flip:** set `A1S_CI_PRIVATE_REPO=chucklehead-dev/a1s-ci` in the public
   repo. The public AWS jobs now self-disable; `live-ci-dispatch.yml` forwards
   to the private repo.
7. Narrow OIDC: set `TF_VAR_github_repo=a1s-ci` (drop the `a1s` subjects) and
   re-apply.
8. Optional: delete the now-inert `terraform-ci.yml`, `bombadil-live.yml`, and
   `cleanup.yml` from the public repo (they only carry generic logic, no IDs).

**Rollback:** unset `A1S_CI_PRIVATE_REPO`; the public workflows resume (re-add
the `a1s` OIDC subjects if you narrowed in step 7).

---

## How each lane runs after cutover

- **terraform plan/apply** — public push to `main` (or a same-repo PR) touching
  `terraform/**` fires `live-ci-dispatch.yml`, which dispatches
  `terraform-apply` (push) or `terraform-plan` (PR) to `a1s-ci`. The private
  job checks out `a1s@sha`, runs `tofu`, and (for plans) posts a
  `ci-private/terraform-plan` commit status back to the PR's SHA. Fork PRs are
  excluded.
- **live bombadil** — run **Live Bombadil (private)** in `a1s-ci` via
  *workflow_dispatch* (manual, as today), or dispatch `bombadil-live` to it.
- **cleanup** — scheduled in `a1s-ci` (every 4h), same `stacks`/`dry_run`
  inputs and the SSM-session warning as before.
