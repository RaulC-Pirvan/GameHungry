# Policy "admin": day-to-day administration of OpenBao (task 9.4), used instead of the root token.
# Can manage secrets, policies, auth methods and engines, and take backups.
# Kept for root only (generated on demand with the unseal keys): restoring snapshots,
# rotating the encryption key, raw storage access.

# Health and seal status.
path "sys/health" {
  capabilities = ["read", "sudo"]
}

# Secrets: values, versions and metadata under secret/ (KV v2).
path "secret/*" {
  capabilities = ["create", "read", "update", "patch", "delete", "list"]
}

# Secrets engines: list, enable, tune and disable mounts.
path "sys/mounts" {
  capabilities = ["read"]
}
path "sys/mounts/*" {
  capabilities = ["create", "read", "update", "delete", "list", "sudo"]
}

# AWS secrets engine (task 9.7): root credentials (OpenBao never returns the secret key),
# their rotation, roles, and deploy credentials for local deploys (make deploy-local).
path "aws/config/*" {
  capabilities = ["create", "read", "update"]
}
path "aws/roles/*" {
  capabilities = ["create", "read", "update", "delete", "list"]
}
path "aws/creds/deploy" {
  capabilities = ["read"]
}

# Policies. Whoever can write policies can grant themselves more: admin is trusted, but it is
# a revocable, expiring, audited identity, unlike the root token.
path "sys/policies/acl" {
  capabilities = ["list"]
}
path "sys/policies/acl/*" {
  capabilities = ["create", "read", "update", "delete", "list", "sudo"]
}

# Auth methods (userpass now, AppRole for Jenkins in 9.5): enable them and manage their users and roles.
path "sys/auth" {
  capabilities = ["read"]
}
path "sys/auth/*" {
  capabilities = ["create", "update", "delete", "sudo"]
}
path "auth/*" {
  capabilities = ["create", "read", "update", "delete", "list", "sudo"]
}

# Ask what any token may do on a path (no secret is read); used by scripts/openbao-apply-access.sh.
path "sys/capabilities" {
  capabilities = ["update"]
}

# Backups: take a Raft snapshot (make openbao-snapshot). Restoring one stays root-only.
path "sys/storage/raft/snapshot" {
  capabilities = ["read"]
}

# Audit devices are declared in config.hcl; admin can only see them.
path "sys/audit" {
  capabilities = ["read", "sudo"]
}
