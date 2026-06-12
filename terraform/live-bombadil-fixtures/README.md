# Live Bombadil AWS Fixtures

This Terraform creates deterministic, low-cost AWS resources for the manual
`Live Bombadil` GitHub Actions workflow. Apply it manually before running the
workflow; CI assumes these fixtures already exist.

The fixture resources are intentionally no-run or empty resources:

- one read-only IAM role per fixture account
- one empty S3 bucket per fixture account
- one VPC, subnet, and security group per fixture account
- one IAM read-only policy attached to the fixture role

Prerequisites:

- four AWS accounts
- a Terraform execution role in each account, supplied as
  `terraform_role_arns`
- one or more CI principal ARNs allowed to assume the read-only fixture roles

Account-specific values (account IDs, regions, role ARNs) are never
committed to this repo. In CI, the OpenTofu workflow in the PRIVATE companion
repo (`chucklehead-dev/a1s-ci`, where the AWS-touching lanes live so their
logs stay private — see `ci-private/README.md`) feeds them as `TF_VAR_*`
environment variables from that repo's GitHub repository variables.
For a local run, export the same `TF_VAR_*` variables (or put them in a
`*.auto.tfvars` file, which `terraform/.gitignore` keeps out of git):

```bash
export TF_VAR_fixture_account_ids='["<acct-1>","<acct-2>","<acct-3>","<acct-4>"]'
export TF_VAR_fixture_regions='["<region-1>","<region-2>","<region-3>","<region-4>"]'
export TF_VAR_terraform_role_arns='["arn:aws:iam::<acct-1>:role/<deployer-role>","arn:aws:iam::<acct-2>:role/<deployer-role>","arn:aws:iam::<acct-3>:role/<deployer-role>","arn:aws:iam::<acct-4>:role/<deployer-role>"]'
export TF_VAR_ci_principal_arns='["arn:aws:iam::<central-acct>:role/<test-lane-role>"]'
terraform init
terraform apply
```

Use the `fixture_account_ids`, `fixture_regions`, and `fixture_role_name`
outputs as inputs to the Live Bombadil workflow in `chucklehead-dev/a1s-ci`.

