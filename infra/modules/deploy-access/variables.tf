# Inputs of the module, set by each environment.

variable "prefix" {
  description = "Prefix for IAM names, e.g. gamehungry-local."
  type        = string
}

variable "site_bucket_arn" {
  description = "ARN of the bucket a deploy syncs the generated site to."
  type        = string
}

variable "distribution_arn" {
  description = "ARN of the CloudFront distribution a deploy invalidates."
  type        = string
}
