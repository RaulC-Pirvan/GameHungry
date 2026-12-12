#!/usr/bin/env bash
# AWS secrets engine (task 9.7): OpenBao issues deploy credentials valid for 15 minutes by
# assuming the deploy role (infra/modules/deploy-access) as the "openbao" IAM user.
# Run as admin (source scripts/bao-login.sh) after "make tf-apply" and "make openbao-access".
# Re-runnable. NEW_ROOT_KEY=1 gives OpenBao a fresh key (e.g. after recreating the IAM user).
# Prints no secret key: the openbao user's key goes from the AWS CLI straight into OpenBao
# through stdin, then OpenBao rotates it, so nobody outside OpenBao knows the final key.
set -euo pipefail

CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}        # override to test against another container
AWS_ENDPOINT=${AWS_ENDPOINT_FOR_OPENBAO:-http://floci:4566} # how OpenBao reaches AWS; empty on real AWS
REGION=${AWS_REGION:-eu-central-1}
TF="terraform -chdir=${TF_ENV_DIR:-infra/envs/local}"
read -r -a AWS_CLI <<<"${AWS_CLI:-aws --profile floci}"     # the CLI that creates the first key (admin rights)
# The CLI that runs with temporary credentials: no --profile, which would override them.
read -r -a DEPLOY_CLI <<<"${DEPLOY_CLI:-aws --endpoint-url http://localhost:4566 --region $REGION}"

: "${BAO_TOKEN:?log in first: source scripts/bao-login.sh}"

bao() { docker exec -e BAO_TOKEN "$CONTAINER" bao "$@"; }
bao_in() { docker exec -i -e BAO_TOKEN "$CONTAINER" bao "$@"; }

user=$($TF output -raw openbao_user_name)
role_arn=$($TF output -raw deploy_role_arn)

# 1. The engine, once, at aws/.
if bao secrets list -format=json | jq -e 'has("aws/")' >/dev/null; then
  echo "aws engine already enabled"
else
  bao secrets enable -description="Short-lived AWS credentials" aws >/dev/null
  echo "enabled aws engine at aws/"
fi

# 2. Root credentials: only when OpenBao has none yet, or on request.
current=$(bao read -format=json aws/config/root 2>/dev/null | jq -r '.data.access_key // empty' || true)
if [ -z "$current" ] || [ "${NEW_ROOT_KEY:-0}" = 1 ]; then
  # IAM allows 2 keys per user; the old ones only ever belonged to OpenBao, so remove them.
  for key in $("${AWS_CLI[@]}" iam list-access-keys --user-name "$user" --query 'AccessKeyMetadata[].AccessKeyId' --output text); do
    "${AWS_CLI[@]}" iam delete-access-key --user-name "$user" --access-key-id "$key"
  done
  # New key -> JSON body for aws/config/root, via stdin only (never in arguments or on screen).
  "${AWS_CLI[@]}" iam create-access-key --user-name "$user" --output json \
    | jq --arg region "$REGION" --arg ep "$AWS_ENDPOINT" '{
        access_key: .AccessKey.AccessKeyId, secret_key: .AccessKey.SecretAccessKey, region: $region
      } + (if $ep == "" then {} else {iam_endpoint: $ep, sts_endpoint: $ep} end)' \
    | bao_in write aws/config/root - >/dev/null
  # OpenBao replaces that key with one only it knows, and deletes the one that passed through here.
  bao write -f aws/config/rotate-root >/dev/null
  echo "root credentials set for IAM user $user and rotated by OpenBao"
else
  echo "root credentials already set (NEW_ROOT_KEY=1 to replace them)"
fi

# 3. The deploy role: STS AssumeRole, 15 minutes (the AWS minimum for STS credentials).
bao write aws/roles/deploy credential_type=assumed_role role_arns="$role_arn" \
  default_sts_ttl=15m max_sts_ttl=15m >/dev/null
echo "role deploy saved (assumes $role_arn, 15 minutes)"

# 4. Smoke test: get credentials and ask AWS who they belong to. Only the identity is printed.
creds=$(bao read -format=json aws/creds/deploy)
identity=$(AWS_ACCESS_KEY_ID=$(jq -r .data.access_key <<<"$creds") \
  AWS_SECRET_ACCESS_KEY=$(jq -r .data.secret_key <<<"$creds") \
  AWS_SESSION_TOKEN=$(jq -r .data.session_token <<<"$creds") \
  "${DEPLOY_CLI[@]}" sts get-caller-identity --query Arn --output text)
echo "test credentials: $identity, valid $(jq -r .lease_duration <<<"$creds")s"
unset creds
