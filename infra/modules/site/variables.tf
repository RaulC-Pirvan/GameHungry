# Inputs of the module, set by each environment.

variable "prefix" {
  description = "Prefix for bucket names. S3 names are global across all AWS accounts, so it must be unique."
  type        = string
}