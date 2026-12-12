#!/usr/bin/env bash
# One-time migration (task 9.3): copies the secrets from .env and the "floci" AWS profile into OpenBao.
# Needs an unsealed OpenBao and BAO_TOKEN exported (root for now). Prints paths and field names, never values.
# Safe to re-run: the engine is enabled only once; each run adds a new version of every secret.
set -euo pipefail

ENV_FILE=${ENV_FILE:-.env}                              # override to test with a fake file
CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}    # override to test against another container
AWS_PROFILE_NAME=${AWS_PROFILE_NAME:-floci}

: "${BAO_TOKEN:?export BAO_TOKEN first (read -rs BAO_TOKEN && export BAO_TOKEN)}"

# bao inside the container; -i so values can be piped through stdin, never passed as arguments.
bao() { docker exec -i -e BAO_TOKEN "$CONTAINER" bao "$@"; }

# Write a secret: the JSON object comes on stdin ("-"), so values stay out of process lists.
put_json() {
  local path=$1 used_by=$2
  bao kv put -mount=secret "$path" - >/dev/null
  bao kv metadata patch -mount=secret -custom-metadata="used_by=$used_by" "$path" >/dev/null
  echo "  wrote secret/$path"
}

# JSON from name=value pairs read on stdin (python does the escaping).
to_json() { python3 -c 'import sys, json; print(json.dumps(dict(l.rstrip("\n").split("=", 1) for l in sys.stdin)))'; }

# Read one KEY=value line literally, like docker compose does; never "source" .env (that would run it as shell).
env_get() {
  local value
  value=$(grep -m1 "^$1=" "$ENV_FILE" | cut -d= -f2-) || true
  [ -n "$value" ] || { echo "$1 is missing or empty in $ENV_FILE" >&2; exit 1; }
  printf '%s' "$value"
}
JENKINS_ADMIN_PASSWORD=$(env_get JENKINS_ADMIN_PASSWORD)
GITHUB_TOKEN=$(env_get GITHUB_TOKEN)
GITHUB_WEBHOOK_SECRET=$(env_get GITHUB_WEBHOOK_SECRET)
AWS_KEY_ID=$(aws configure get aws_access_key_id --profile "$AWS_PROFILE_NAME")
AWS_SECRET=$(aws configure get aws_secret_access_key --profile "$AWS_PROFILE_NAME")
AWS_REGION_NAME=$(aws configure get region --profile "$AWS_PROFILE_NAME")

# KV version 2 at secret/, once.
if bao secrets list -format=json | python3 -c 'import sys, json; sys.exit(0 if "secret/" in json.load(sys.stdin) else 1)'; then
  echo "KV engine already at secret/"
else
  bao secrets enable -path=secret -version=2 -description="GameHungry secrets (KV v2)" kv >/dev/null
  echo "enabled KV v2 at secret/"
fi

echo "writing secrets:"
printf 'password=%s\n' "$JENKINS_ADMIN_PASSWORD" | to_json | put_json jenkins/admin jenkins-jcasc
printf 'username=%s\ntoken=%s\n' "RaulC-Pirvan" "$GITHUB_TOKEN" | to_json | put_json jenkins/github jenkins-jcasc
printf 'secret=%s\n' "$GITHUB_WEBHOOK_SECRET" | to_json | put_json jenkins/webhook jenkins-jcasc
printf 'access_key_id=%s\nsecret_access_key=%s\nregion=%s\n' "$AWS_KEY_ID" "$AWS_SECRET" "$AWS_REGION_NAME" \
  | to_json | put_json ci/aws-local ci-publish-local

# Summary without values: path, field names, current version.
echo "result:"
for path in jenkins/admin jenkins/github jenkins/webhook ci/aws-local; do
  bao kv get -mount=secret -format=json "$path" | python3 -c '
import sys, json
d = json.load(sys.stdin)["data"]
fields, version = sorted(d["data"]), d["metadata"]["version"]
print(f"  secret/{sys.argv[1]}: fields={fields} version={version}")' "$path"
done
