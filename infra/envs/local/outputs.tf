# Re-export the module outputs, so "terraform output" shows them for this environment.

output "site_bucket_name" {
  value = module.site.site_bucket_name
}

output "media_bucket_name" {
  value = module.site.media_bucket_name
}
output "openbao_user_name" {
  value = module.deploy_access.openbao_user_name
}

output "deploy_role_arn" {
  value = module.deploy_access.deploy_role_arn
}
