# Local environment: the "site" module, created in Floci instead of AWS.
# Floci must be running: make up

provider "aws" {
  region = "eu-central-1" # same region as prod, so names and behaviour match

  # Floci accepts any credentials; these are fake on purpose, never real keys.
  access_key = "test"
  secret_key = "test"

  # Skip calls that only make sense on real AWS.
  skip_credentials_validation = true # don't verify the keys with STS
  skip_metadata_api_check     = true # don't look for EC2 instance credentials
  skip_requesting_account_id  = true # don't ask AWS for the account ID

  # Floci serves buckets at localhost:4566/<bucket>, not <bucket>.localhost.
  s3_use_path_style = true

  # Every AWS service Terraform calls must point at Floci.
  endpoints {
    s3         = "http://localhost:4566"
    sts        = "http://localhost:4566"
    iam        = "http://localhost:4566"
    cloudfront = "http://localhost:4566"
  }
}

module "site" {
  source = "../../modules/site"

  prefix        = "gamehungry-local"
  force_destroy = true # local only: allow destroy even when buckets have files
}
# CloudFront in front of the site bucket (task 10.4), to test invalidations.
module "cdn" {
  source = "../../modules/cdn"

  name                        = "gamehungry-local-site"
  bucket_regional_domain_name = module.site.site_bucket_regional_domain_name
}

# OpenBao's AWS secrets engine issues 15-minute deploy credentials from this (task 9.7).
module "deploy_access" {
  source = "../../modules/deploy-access"

  prefix           = "gamehungry-local"
  site_bucket_arn  = module.site.site_bucket_arn
  distribution_arn = module.cdn.distribution_arn
}
