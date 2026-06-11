output "region" {
  value = var.region
}

output "bucket_name" {
  description = "The S3 sample-objects bucket (the S3 object browser target)."
  value       = aws_s3_bucket.samples.bucket
}

output "dynamodb_table_name" {
  description = "The DynamoDB table (the query-first viewer target). Seeded partition: customer#alice."
  value       = aws_dynamodb_table.fixture.name
}

output "kinesis_stream_name" {
  description = "The Kinesis stream (the shard tailer target). Seed it with scripts/seed-kinesis.sh before a read run."
  value       = aws_kinesis_stream.fixture.name
}

output "sqs_queue_url" {
  description = "The SQS queue URL (the bounded-poll PEEK target). Seed with scripts/seed-sqs.sh; purge with scripts/teardown-sqs.sh."
  value       = aws_sqs_queue.fixture.url
}

output "sqs_dlq_url" {
  description = "The SQS dead-letter queue URL (the redrive-from source)."
  value       = aws_sqs_queue.dlq.url
}

output "lambda_function_name" {
  description = "The echo Lambda (the invoke feature's mutation-lane target)."
  value       = aws_lambda_function.echo.function_name
}
