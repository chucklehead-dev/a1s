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

Example:

```bash
terraform init
terraform apply \
  -var 'fixture_account_ids=["111111111111","222222222222","333333333333","444444444444"]' \
  -var 'terraform_role_arns=["arn:aws:iam::111111111111:role/TerraformAdmin","arn:aws:iam::222222222222:role/TerraformAdmin","arn:aws:iam::333333333333:role/TerraformAdmin","arn:aws:iam::444444444444:role/TerraformAdmin"]' \
  -var 'ci_principal_arns=["arn:aws:iam::111111111111:role/GitHubActionsA1S"]'
```

Use the `fixture_account_ids`, `fixture_regions`, and `fixture_role_name`
outputs as inputs to `.github/workflows/bombadil-live.yml`.

