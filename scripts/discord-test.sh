#!/usr/bin/env bash
# Sends a test message to the Discord webhook stored in OpenBao (task 10.7), the same kind of
# message the pipeline sends for main builds. Needs BAO_TOKEN (source scripts/bao-login.sh).
# The webhook URL is never printed and never put in a command argument.
set -euo pipefail

CONTAINER=${OPENBAO_CONTAINER:-gamehungry-openbao-1}
: "${BAO_TOKEN:?log in first: source scripts/bao-login.sh}"

url=$(docker exec -e BAO_TOKEN "$CONTAINER" bao kv get -mount=secret -field=webhook_url jenkins/discord)
commit=$(git rev-parse HEAD)
payload=$(jq -n --arg subject "$(git log -1 --pretty=%s)" --arg commit "$commit" '{
  username: "GameHungry CI",
  embeds: [{
    title: "Test notification (make discord-test)",
    color: 3447003,
    description: $subject,
    fields: [
      {name: "Commit", value: "[\($commit[:12])](https://github.com/RaulC-Pirvan/GameHungry/commit/\($commit))", inline: true},
      {name: "Duration", value: "0 sec", inline: true}
    ]
  }]
}')

# curl reads the URL from a config on stdin (-K -), so it is not visible in the process list.
printf 'url = "%s"\n' "$url" | curl -fsS --max-time 10 -K - -H "Content-Type: application/json" --data "$payload" \
  && echo "sent: check the Discord channel"
unset url
