# The module declares which providers it needs, but never configures them:
# the environment that uses it decides where they point (Floci or real AWS).
terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}