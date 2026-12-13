#!/usr/bin/env bash
# Set one field of a secret in OpenBao (task 9.5), e.g. after rotating the GitHub token:
#   make secret-set p=jenkins/github f=token
# The value is read at a hidden prompt and sent through stdin; other fields of the secret are kept (patch).
# Needs BAO_TOKEN (source scripts/bao-login.sh). Jenkins reads new values on next use; only
# secret/jenkins/admin (read at boot) needs a restart: make jenkins.
set -euo pipefail

CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}
path=${1:?usage: $0 <path under secret/> <field>}
field=${2:?usage: $0 <path under secret/> <field>}

: "${BAO_TOKEN:?log in first: source scripts/bao-login.sh}"

read -rsp "New value for secret/$path field $field: " value; echo
[ -n "$value" ] || { echo "empty value, nothing changed" >&2; exit 1; }

# {field: value} as JSON on stdin. "kv patch" adds a version and keeps the other fields; it only
# works on an existing secret, so a new one is created with "kv put".
if docker exec -e BAO_TOKEN "$CONTAINER" bao kv metadata get -mount=secret "$path" >/dev/null 2>&1; then
  verb=patch
else
  verb=put
fi
printf '%s' "$value" | python3 -c 'import sys, json; print(json.dumps({sys.argv[1]: sys.stdin.read()}))' "$field" \
  | docker exec -i -e BAO_TOKEN "$CONTAINER" bao kv "$verb" -mount=secret "$path" - >/dev/null
unset value
echo "updated secret/$path ($field), now version $(docker exec -e BAO_TOKEN "$CONTAINER" bao kv metadata get -mount=secret -format=json "$path" \
  | python3 -c 'import sys, json; print(json.load(sys.stdin)["data"]["current_version"])')"
