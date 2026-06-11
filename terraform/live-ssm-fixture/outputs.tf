output "instance_id" {
  description = "The SSM-managed fixture instance (the '!' session target)."
  value       = aws_instance.fixture.id
}

output "region" {
  value = var.region
}

output "instance_role_name" {
  value = aws_iam_role.instance.name
}
