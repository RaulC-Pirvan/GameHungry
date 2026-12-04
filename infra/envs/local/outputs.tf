# Re-export the module outputs, so "terraform output" shows them for this environment.

output "site_bucket_name" {
  value = module.site.site_bucket_name
}

output "media_bucket_name" {
  value = module.site.media_bucket_name
}