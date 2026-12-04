# Versions used by the local (Floci) environment.
terraform {
  required_version = ">= 1.10" # older versions may not support everything we use

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0" # any 6.x, never 7.0 (a major version can break things)
    }
  }
}