#!/usr/bin/env bash
# Exports a dashboard from the running Grafana into the repo, ready to be provisioned: the
# way back for a dashboard built or changed in the UI (saved with "Save as", since provisioned
# ones can't be saved over). Drops "id" and "version", which belong to that Grafana's database.
# Usage: scripts/grafana-export.sh <dashboard uid> <output .json> <password file>
set -euo pipefail

uid="${1:?usage: $0 <dashboard uid> <output .json> <password file>}"
out="${2:?usage: $0 <dashboard uid> <output .json> <password file>}"
pwfile="${3:?usage: $0 <dashboard uid> <output .json> <password file>}"

# The password reaches curl on stdin (-K -), never on a command line.
json=$({ printf 'user = "admin:'; cat "$pwfile"; printf '"\n'; } \
  | curl -fsS -K - "http://localhost:3000/api/dashboards/uid/$uid") || {
  echo "Grafana has no dashboard with uid $uid (or isn't running)." >&2
  exit 1
}

mkdir -p "$(dirname "$out")"
printf '%s' "$json" | python3 -c '
import json, sys
d = json.load(sys.stdin)["dashboard"]
for k in ("id", "version"):
    d.pop(k, None)
json.dump(d, sys.stdout, indent=2, sort_keys=True)
print()
' > "$out.part"
mv "$out.part" "$out"
echo "Wrote $out. Check it (go test ./deploy/), then commit it; Grafana loads it within 30s."
