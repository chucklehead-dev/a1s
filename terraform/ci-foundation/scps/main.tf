# Four SCPs attached to the ci-sandbox OU (AWS allows max five direct
# attachments per OU; FullAWSAccess stays attached at the root).
#
# Posture note: SCPs never GRANT — they only fence. The default-deny here is
# achieved by keeping FullAWSAccess and overlaying a service ALLOWLIST deny
# (everything not listed is denied), rather than detaching FullAWSAccess and
# writing Allow SCPs. The overlay approach degrades safely: detaching one of
# these SCPs widens the fence but never breaks running workloads silently.
#
# Each policy statement carries a Why* Sid; each resource below restates it.

locals {
  exempt_principal_arns_json = jsonencode(var.exempt_principal_arn_patterns)
}

# WHY: fresh accounts come with a root user, billing access, and the ability
# to leave the org or mint IAM users with long-lived keys. None of that has a
# CI use; all of it can "break the account" or the OIDC-only credential
# design.
resource "aws_organizations_policy" "baseline_protections" {
  name        = "a1s-ci-baseline-protections"
  description = "Deny root usage, org escape, billing changes, and IAM user/key creation in ci-sandbox accounts."
  type        = "SERVICE_CONTROL_POLICY"
  content     = file("${path.module}/policies/baseline-protections.json")
}

# WHY: the CI roles and their boundaries are the trust anchor of the whole
# design. If poweruser (or a compromised pipeline) could edit them, every
# other guardrail is one PutRolePolicy away from gone. Only the bootstrap /
# break-glass principals may touch a1s-ci-* IAM objects or CloudTrail
# configuration.
resource "aws_organizations_policy" "protect_ci_roles_and_cloudtrail" {
  name        = "a1s-ci-protect-roles-and-cloudtrail"
  description = "Deny modification of a1s-ci-* roles/policies and CloudTrail config except by break-glass principals."
  type        = "SERVICE_CONTROL_POLICY"
  content = templatefile("${path.module}/policies/protect-ci-roles-and-cloudtrail.json.tftpl", {
    ci_role_name_prefix   = var.ci_role_name_prefix
    exempt_principal_arns = local.exempt_principal_arns_json
  })
}

# WHY: a small region allowlist bounds blast radius, simplifies the sweeper,
# and caps spend. Global services are exempted via NotAction (IAM/STS/
# Route53/etc. resolve to a single global home region or none at all).
resource "aws_organizations_policy" "region_allowlist" {
  name        = "a1s-ci-region-allowlist"
  description = "Deny non-global actions outside the allowed regions."
  type        = "SERVICE_CONTROL_POLICY"
  content = templatefile("${path.module}/policies/region-allowlist.json.tftpl", {
    allowed_regions       = jsonencode(var.allowed_regions)
    exempt_principal_arns = local.exempt_principal_arns_json
  })
}

# WHY: cost guardrail by allowlist — fixtures and tests use a known service
# set; anything else (SageMaker, Redshift, Bedrock, ...) is denied before it
# can cost money. Instance-type and capacity-purchase denies keep EC2 (which
# must stay allowlisted for the VPC fixtures) from becoming the loophole.
resource "aws_organizations_policy" "service_allowlist" {
  name        = "a1s-ci-service-allowlist"
  description = "Deny all services outside the CI test set; cap EC2 instance types; deny capacity purchases."
  type        = "SERVICE_CONTROL_POLICY"
  content = templatefile("${path.module}/policies/service-allowlist.json.tftpl", {
    allowed_service_actions = jsonencode([for s in var.allowed_services : "${s}:*"])
    allowed_instance_types  = jsonencode(var.allowed_instance_types)
    exempt_principal_arns   = local.exempt_principal_arns_json
  })
}

resource "aws_organizations_policy_attachment" "baseline_protections" {
  policy_id = aws_organizations_policy.baseline_protections.id
  target_id = var.ou_id
}

resource "aws_organizations_policy_attachment" "protect_ci_roles_and_cloudtrail" {
  policy_id = aws_organizations_policy.protect_ci_roles_and_cloudtrail.id
  target_id = var.ou_id
}

# The central account lives outside the ci-sandbox OU (see variables.tf);
# opt it into the role guard here without dragging in the region/service
# allowlists, which are sized for the target sandboxes.
resource "aws_organizations_policy_attachment" "protect_ci_roles_additional" {
  for_each = toset(var.protect_additional_target_ids)

  policy_id = aws_organizations_policy.protect_ci_roles_and_cloudtrail.id
  target_id = each.value
}

resource "aws_organizations_policy_attachment" "region_allowlist" {
  policy_id = aws_organizations_policy.region_allowlist.id
  target_id = var.ou_id
}

resource "aws_organizations_policy_attachment" "service_allowlist" {
  policy_id = aws_organizations_policy.service_allowlist.id
  target_id = var.ou_id
}
