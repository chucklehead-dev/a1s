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
   └─ live-ci-dispatch.yml  ──workflow_dispatch(sha)───┐      ← only public-side AWS piece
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
> a separately-triggered run (`workflow_dispatch` into the private repo) keeps
> logs private.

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

Both repos also need the **GitHub App** id (see below):

| Variable | Repo | Value |
| --- | --- | --- |
| `A1S_CI_PRIVATE_REPO` | public `a1s` | `chucklehead-dev/a1s-ci` — also performs the cutover; leave unset to keep AWS CI in the public repo |
| `A1S_CI_PRIVATE_REPO_NAME` | public `a1s` | `a1s-ci` (optional — scopes the dispatcher's App token; empty = all installed repos) |
| `CI_APP_ID` | public `a1s` **and** `a1s-ci` | the App's numeric App ID |
| `A1S_APP_REPO_NAME` | private `a1s-ci` | `a1s` (optional — defaults to `a1s`; scopes the checkout/status token) |
| `A1S_APP_REPO` | private `a1s-ci` | `chucklehead-dev/a1s` (optional — defaults to this) |

## Auth: one GitHub App, no long-lived tokens

Cross-repo auth uses a single **GitHub App** that the workflows exchange for
short-lived installation tokens via `actions/create-github-app-token`. No PATs
to rotate, no static cross-repo secrets. (The default `GITHUB_TOKEN` cannot
reach another repo, which is why an App is needed.)

**Create it** (org `chucklehead-dev` → Settings → Developer settings → GitHub
Apps → New):

- **Repository permissions:** Metadata: Read; Contents: Read; Commit statuses:
  Read & write; Actions: Read & write. (Webhook: uncheck "Active".)
- **Install** it on **both** `a1s` and `a1s-ci` (only those two).
- **Generate a private key** (downloads a `.pem`) and note the **App ID**.

**Store it** (the App ID is not sensitive — a variable; the key is a secret):

| Name | Kind | Repos |
| --- | --- | --- |
| `CI_APP_ID` | variable | `a1s` and `a1s-ci` |
| `CI_APP_PRIVATE_KEY` | secret | `a1s` and `a1s-ci` |

```bash
gh variable set CI_APP_ID --repo chucklehead-dev/a1s    --body "<app-id>"
gh variable set CI_APP_ID --repo chucklehead-dev/a1s-ci --body "<app-id>"
# Never paste the key into a chat/log — pipe the file straight in:
gh secret set CI_APP_PRIVATE_KEY --repo chucklehead-dev/a1s    < app.private-key.pem
gh secret set CI_APP_PRIVATE_KEY --repo chucklehead-dev/a1s-ci < app.private-key.pem
```

Which token does what: the public dispatcher mints an `Actions:write` token for
`a1s-ci` (to start the workflow); the private jobs mint a `Contents:read` +
`Statuses:write` token for `a1s` (checkout + commit status). Same App, scoped
per use. The `A1S_CI_BUDGET_EMAIL` secret stays admin-only (ci-foundation), as
before.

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

1. Create `chucklehead-dev/a1s-ci` (private); copy `ci-private/.github/` into
   its root. (Already done if you are reading this in the live repo.)
2. Set the `A1S_CI_*` variables in `a1s-ci`.
3. Create the GitHub App, install it on both repos, and set `CI_APP_ID`
   (variable) + `CI_APP_PRIVATE_KEY` (secret) in **both** repos (see
   *Auth: one GitHub App* above). Optionally set `A1S_CI_PRIVATE_REPO_NAME`
   (`a1s-ci`) in the public repo to scope the dispatcher token.
4. OIDC: add the `a1s-ci` subjects (dual-trust) and re-apply `ci-foundation`.
5. Smoke-test: in `a1s-ci`, run **OpenTofu (private)** via *workflow_dispatch*
   (`ref: main`, `mode: plan`). Confirm App-token checkout → OIDC → plan
   succeeds with private logs.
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
  `terraform/**` fires `live-ci-dispatch.yml`, which triggers the private
  **OpenTofu** workflow via `workflow_dispatch` with `mode=apply` (push) or
  `mode=plan` (PR). The private job checks out `a1s@sha`, runs `tofu`, and (for
  plans) posts a
  `ci-private/terraform-plan` commit status back to the PR's SHA. Fork PRs are
  excluded.
- **live bombadil** — run **Live Bombadil (private)** in `a1s-ci` via
  *workflow_dispatch* (manual, as today), or dispatch `bombadil-live` to it.
- **cleanup** — scheduled in `a1s-ci` (every 4h), same `stacks`/`dry_run`
  inputs and the SSM-session warning as before.
