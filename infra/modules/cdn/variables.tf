# Inputs of the module, set by each environment.

variable "name" {
  description = "Distribution comment, unique per environment; the deploy looks the distribution up by it."
  type        = string
}

variable "bucket_regional_domain_name" {
  description = "Regional domain name of the site bucket, e.g. <bucket>.s3.eu-central-1.amazonaws.com."
  type        = string
}
