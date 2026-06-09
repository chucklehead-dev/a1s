output "fixture_role_arn" {
  value = aws_iam_role.fixture.arn
}

output "bucket_name" {
  value = aws_s3_bucket.fixture.bucket
}

