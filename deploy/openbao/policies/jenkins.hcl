# Policy "jenkins": what the Jenkins controller may do in OpenBao (task 9.4).
# Read-only, and only the values it needs. Nothing else is allowed: OpenBao denies by default.
# Paths are API paths: for KV v2, "secret/data/..." holds the values (the CLI hides the "data/").

# Jenkins' own secrets: admin password (JCasC, at boot), GitHub token and webhook secret (Vault credentials, on use).
path "secret/data/jenkins/*" {
  capabilities = ["read"]
}

# Build-stage secrets, read by the pipeline inside a single stage (e.g. AWS credentials for publishing).
path "secret/data/ci/*" {
  capabilities = ["read"]
}

# 15-minute AWS credentials for a deploy (task 9.7), issued fresh on every read.
path "aws/creds/deploy" {
  capabilities = ["read"]
}

# Not granted on purpose: list (Jenkins knows the exact paths), metadata and old versions,
# any write, and everything under sys/. Token self-management (lookup, renew, revoke itself)
# comes from the built-in "default" policy.
