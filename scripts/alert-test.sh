#!/usr/bin/env bash
# Sends a test alert through Grafana's "discord" contact point, with its stored webhook and our
# message template: the same path as a real alert's notification (Grafana's "Test" button).
# Usage: scripts/alert-test.sh <grafana password file>
set -euo pipefail

pwfile="${1:?usage: $0 <grafana password file>}"
api=http://localhost:3000/apis/notifications.alerting.grafana.app/v1beta1/namespaces/default/receivers

# The password reaches curl on stdin (-K -), never on a command line.
grafana() { { printf 'user = "admin:'; cat "$pwfile"; printf '"\n'; } | curl -fsS -K - "$@"; }

# Receivers have generated names; find the one titled "discord" and its integration's uid.
read -r name uid < <(grafana "$api" | jq -r '.items[] | select(.spec.title == "discord")
  | "\(.metadata.name) \(.spec.integrations[0].uid)"')
if [[ -z "${name:-}" ]]; then
  echo "Grafana has no \"discord\" contact point (is monitoring running?)." >&2
  exit 1
fi

# secureFields.url: use the webhook Grafana stored, which we never see.
body=$(jq -n --arg uid "$uid" '{
  integration: {
    uid: $uid, type: "discord", version: "v1", secureFields: {url: true},
    settings: {title: "{{ template \"gamehungry.title\" . }}", message: "{{ template \"gamehungry.message\" . }}"}
  },
  alert: {
    labels: {alertname: "Test alert", severity: "info"},
    annotations: {
      summary: "Test alert from make alert-test",
      description: "If you read this on Discord, Grafana alerts reach you."
    }
  }
}')
grafana -X POST -H 'Content-Type: application/json' --data "$body" "$api/$name/test" \
  | jq -e '.status == "success"' >/dev/null \
  && echo "Test alert sent: check the Discord channel."
