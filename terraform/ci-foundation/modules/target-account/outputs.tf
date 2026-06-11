output "provisioner_role_arn" {
  value = aws_iam_role.provisioner.arn
}

output "poweruser_role_arn" {
  value = aws_iam_role.poweruser.arn
}

output "readonly_role_arn" {
  value = aws_iam_role.readonly.arn
}

output "resource_boundary_arn" {
  description = "Pass to fixture stacks as the mandatory permissions_boundary for created roles."
  value       = aws_iam_policy.resource_boundary.arn
}
