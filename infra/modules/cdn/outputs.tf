# Values the module returns to the environment.

output "distribution_id" {
  description = "Distribution ID, e.g. for aws cloudfront create-invalidation."
  value       = aws_cloudfront_distribution.site.id
}

output "distribution_arn" {
  description = "Distribution ARN (used in IAM policies)."
  value       = aws_cloudfront_distribution.site.arn
}

output "domain_name" {
  description = "The distribution's *.cloudfront.net host name."
  value       = aws_cloudfront_distribution.site.domain_name
}
