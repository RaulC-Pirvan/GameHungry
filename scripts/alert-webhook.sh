#!/usr/bin/env bash
# Copies the Discord webhook from OpenBao (secret/jenkins/discord, task 10.7) into the secret
# file Grafana's contact point reads, so alerts go to the channel Jenkins posts to.
# Needs BAO_TOKEN (source scripts/bao-login.sh). The URL is never printed.
# Usage: scripts/alert-webhook.sh <webhook file>
set -euo pipefail

file="${1:?usage: $0 <webhook file>}"
CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}
: "${BAO_TOKEN:?log in first: source scripts/bao-login.sh}"

url=$(docker exec -e BAO_TOKEN "$CONTAINER" bao kv get -mount=secret -field=webhook_url jenkins/discord)
if [[ ! "$url" =~ ^https://(discord\.com|discordapp\.com)/api/webhooks/[0-9]+/[A-Za-z0-9_-]+$ ]]; then
  echo "secret/jenkins/discord doesn't hold a Discord webhook URL, nothing changed." >&2
  exit 1
fi

# 0640: you read and write it, your group (which the Grafana container joins) only reads it.
umask 027
mkdir -p "$(dirname "$file")"
printf '%s' "$url" > "$file.part"   # no newline: it is used as the URL as is
mv "$file.part" "$file"             # never a half-written file
unset url
echo "Webhook written to $file."
