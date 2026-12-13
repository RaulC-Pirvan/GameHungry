#!/usr/bin/env bash
# Applies OpenBao access config from Git (task 9.4): the policies in deploy/openbao/policies/,
# the userpass auth method and the admin user. Safe to re-run; needs BAO_TOKEN (root the first time, admin later).
# Prints names and capabilities only; the admin password is read at a hidden prompt and sent through stdin.
set -euo pipefail

CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}    # override to test against another container
POLICY_DIR=${POLICY_DIR:-deploy/openbao/policies}
ADMIN_USER=${ADMIN_USER:-admin}

: "${BAO_TOKEN:?export BAO_TOKEN first (read -rs BAO_TOKEN && export BAO_TOKEN)}"

# bao inside the container. Plain "bao" gets no stdin, so it can never swallow what is typed at a prompt;
# "bao_in" (-i) is only for commands that read piped input.
bao() { docker exec -e BAO_TOKEN "$CONTAINER" bao "$@"; }
bao_in() { docker exec -i -e BAO_TOKEN "$CONTAINER" bao "$@"; }

# 1. Policies: one per file, the file name is the policy name. The HCL goes through stdin ("-").
echo "policies:"
for file in "$POLICY_DIR"/*.hcl; do
  name=$(basename "$file" .hcl)
  bao_in policy write "$name" - < "$file" >/dev/null
  echo "  wrote $name"
done

# 2. userpass: username + password login for humans, enabled once.
if bao auth list -format=json | python3 -c 'import sys, json; sys.exit(0 if "userpass/" in json.load(sys.stdin) else 1)'; then
  echo "userpass already enabled"
else
  bao auth enable -description="Human logins" userpass >/dev/null
  echo "enabled userpass"
fi

# 3. Admin user: created once; RESET_ADMIN_PASSWORD=1 sets a new password.
if bao read -format=json "auth/userpass/users/$ADMIN_USER" >/dev/null 2>&1 && [ -z "${RESET_ADMIN_PASSWORD:-}" ]; then
  echo "user $ADMIN_USER exists (RESET_ADMIN_PASSWORD=1 to change its password)"
else
  read -rsp "New password for $ADMIN_USER (min. 16 characters): " pw1; echo
  read -rsp "Repeat it: " pw2; echo
  [ "$pw1" = "$pw2" ] || { echo "passwords differ" >&2; exit 1; }
  [ "${#pw1}" -ge 16 ] || { echo "password too short" >&2; exit 1; }
  # Tokens from this login carry the admin policy, live 1 hour and can be renewed up to 8 hours.
  printf '%s' "$pw1" | python3 -c 'import sys, json; print(json.dumps({"password": sys.stdin.read(),
    "token_policies": "admin", "token_ttl": "1h", "token_max_ttl": "8h"}))' \
    | bao_in write "auth/userpass/users/$ADMIN_USER" - >/dev/null
  unset pw1 pw2
  echo "user $ADMIN_USER saved (policy admin, token TTL 1h, max 8h)"
fi

# 4. Check what a "jenkins" token may do, without reading any secret: capabilities per path.
# Needs a token that may create tokens and read sys/capabilities (root or admin); skipped otherwise.
if tmp=$(bao token create -policy=jenkins -ttl=2m -field=token 2>/dev/null); then
  echo "jenkins policy check (capabilities of a temporary token):"
  for path in secret/data/jenkins/github aws/creds/deploy aws/config/root secret/data/ci/aws-local \
              secret/metadata/jenkins/github secret/data/other sys/mounts sys/policies/acl/jenkins; do
    printf '  %-34s %s\n' "$path" "$(bao token capabilities "$tmp" "$path")"
  done
  bao token revoke "$tmp" >/dev/null
else
  echo "jenkins policy check skipped (this token may not create tokens)"
fi
