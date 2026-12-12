#!/usr/bin/env bash
# Runs a command with deploy credentials from OpenBao (task 9.7), valid for 15 minutes.
# Usage: scripts/with-deploy-creds.sh <command> [args...]   e.g. aws s3 sync dist/ s3://bucket/
# Needs BAO_TOKEN with read on aws/creds/deploy (admin, or Jenkins' jenkins policy).
# The keys exist only in this command's environment and are never printed.
set -euo pipefail

CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}
: "${BAO_TOKEN:?log in first: source scripts/bao-login.sh}"
[ $# -gt 0 ] || { echo "usage: $0 <command> [args...]" >&2; exit 2; }

creds=$(docker exec -e BAO_TOKEN "$CONTAINER" bao read -format=json aws/creds/deploy)
AWS_ACCESS_KEY_ID=$(jq -r .data.access_key <<<"$creds")
AWS_SECRET_ACCESS_KEY=$(jq -r .data.secret_key <<<"$creds")
AWS_SESSION_TOKEN=$(jq -r .data.session_token <<<"$creds")
echo "using deploy credentials from OpenBao, valid $(jq -r .lease_duration <<<"$creds")s" >&2
unset creds

# Temporary keys win only if no profile is selected, so drop any AWS_PROFILE from the caller.
unset AWS_PROFILE
export AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN
exec "$@"
