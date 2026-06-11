# Live SSM Session Fixture

One SSM-managed `t4g.nano` instance for manually exercising the a1s SSM
session feature (`!` on an `AWS::EC2::Instance` row: shell and port-forward
sessions through `session-manager-plugin`). The session data channel cannot
be covered by the SDK mock — the plugin handoff is live-tier coverage, and
this stack is its target.

## This stack is NEVER part of the default fixture lane

`terraform/live-bombadil-fixtures/` stays free-tier-shaped; a running EC2
instance does not. This stack is deliberately separate (maintainer decision,
`docs/recommendations/post-release.md` item 2) with its own state key
(`stacks/live-ssm-fixture/terraform.tfstate`), so the default fixtures apply
never creates or touches it. Apply it only when SSM session work needs a
live target, and destroy it when done.

## Cost (~$3–8/month while applied)

| Item                              | ~Monthly (us-east-1) |
| --------------------------------- | -------------------- |
| `t4g.nano` on-demand (24/7)       | ~$3.10               |
| 8 GB gp3 root volume              | ~$0.64               |
| Public IPv4 address               | ~$3.65               |
| **Total**                         | **~$7.40**           |

Destroyed, the stack costs $0. The public subnet + egress-443-only security
group is a deliberate cost choice: the three SSM interface endpoints a
private placement would need run ~$7/month EACH. The instance accepts no
ingress, requires IMDSv2, and carries only `AmazonSSMManagedInstanceCore`
under the `a1s-ci-resource-boundary` permissions boundary (the
live-bombadil-fixtures conventions).

## Prerequisites

- The `a1s-ci-resource-boundary` policy must exist in the fixture account
  (created by `terraform/ci-foundation`).
- `session-manager-plugin` installed locally for the actual session
  (https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html).

Account-specific values are never committed. Supply them as `TF_VAR_*`
variables (or a `*.auto.tfvars` file, which `terraform/.gitignore` keeps out
of git):

```bash
export TF_VAR_fixture_account_id='<acct>'
export TF_VAR_region='<region>'
export TF_VAR_terraform_role_arn='arn:aws:iam::<acct>:role/<deployer-role>'  # optional

tofu init -backend-config="bucket=<state-bucket>" -backend-config="region=<state-region>"
tofu apply
```

## Using it

Browse `AWS::EC2::Instance` in a scope over the fixture account/region,
select the `a1s-ssm-instance` row, press `!`, pick shell (or port forward),
confirm, and verify the plugin takes the terminal and returns to a1s with a
status line on exit. A freshly created instance takes a minute or two to
register with SSM — until then the modal reports it as not yet managed.

```bash
tofu destroy   # when done; the stack is not meant to idle
```
