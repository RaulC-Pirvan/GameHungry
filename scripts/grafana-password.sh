#!/usr/bin/env bash
# Sets Grafana's admin password: asks for it twice (hidden) and writes the secret file Grafana
# reads on its first start. If Grafana is already running (its DB exists, the file is no longer
# read), it also resets the password in the DB, passed on stdin, never on a command line.
# Usage: scripts/grafana-password.sh <password file> <compose command...>
set -euo pipefail

file="${1:?usage: $0 <password file> <compose command...>}"
shift

read -rsp "New Grafana admin password (min. 12 characters): " pw; echo
read -rsp "Again: " pw2; echo
if [[ "$pw" != "$pw2" ]]; then
  echo "The two passwords differ, nothing changed." >&2
  exit 1
fi
if (( ${#pw} < 12 )); then
  echo "Too short, nothing changed." >&2
  exit 1
fi

# 0640: you read and write it, your group (which the Grafana container joins) only reads it.
umask 027
mkdir -p "$(dirname "$file")"
printf '%s' "$pw" > "$file.part"   # no newline: Grafana would take it as part of the password
mv "$file.part" "$file"            # never a half-written file
echo "Password written to $file."

# A running Grafana has its own copy in its DB: change that one too.
if [[ -n "$("$@" ps -q grafana 2>/dev/null)" ]]; then
  printf '%s\n' "$pw" | "$@" exec -T grafana grafana cli admin reset-admin-password --password-from-stdin >/dev/null
  echo "Running Grafana updated."
fi
unset pw pw2
