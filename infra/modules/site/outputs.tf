# Values the module returns to the environment.

output "site_bucket_name" {
  description = "Bucket where the generated site is synced (used by the publish pipeline)."
  value       = aws_s3_bucket.site.id
}

output "site_bucket_arn" {
  description = "ARN of the site bucket (used in IAM policies)."
  value       = aws_s3_bucket.site.arn
}

output "media_bucket_name" {
  description = "Bucket for review images."
  value       = aws_s3_bucket.media.id
}

output "media_bucket_arn" {
  description = "ARN of the media bucket (used in IAM policies)."
  value       = aws_s3_bucket.media.arn
}

output "site_bucket_regional_domain_name" {
  description = "Regional domain of the site bucket, the CloudFront origin."
  value       = aws_s3_bucket.site.bucket_regional_domain_name
}
