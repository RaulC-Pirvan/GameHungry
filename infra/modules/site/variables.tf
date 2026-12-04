# Inputs of the module, set by each environment.

variable "prefix" {
  description = "Prefix for bucket names. S3 names are global across all AWS accounts, so it must be unique."
  type        = string
}

variable "force_destroy" {
  description = "Allow 'terraform destroy' to delete buckets that still contain files. true locally, false in prod."
  type        = bool
  default     = false # safe default: prod never deletes data by accident
}