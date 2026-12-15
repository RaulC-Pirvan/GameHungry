#!/usr/bin/env bash
# Sets the admin password: asks for it twice (hidden), hashes it with "blog hash-password"
# inside the app image and writes ADMIN_PASSWORD_HASH into .env. The password itself is
# never written anywhere and never appears in a command line.
# Usage: scripts/admin-password.sh <image>
set -euo pipefail

image="${1:?usage: $0 <image>}"
env_file=".env"

read -rsp "New admin password: " pw1; echo
read -rsp "Repeat it: " pw2; echo
if [[ "$pw1" != "$pw2" ]]; then
  echo "Passwords differ, nothing changed." >&2
  exit 1
fi

# The password goes in through stdin; -i keeps stdin open for the container.
hash="$(printf '%s' "$pw1" | docker run --rm -i "$image" hash-password)"
unset pw1 pw2

# Replace the old line (if any). Single quotes: compose must not expand the "$" in the hash.
umask 077 # .env holds secrets: owner-only, like the original
touch "$env_file"
grep -v '^ADMIN_PASSWORD_HASH=' "$env_file" > "$env_file.tmp" || true
printf "ADMIN_PASSWORD_HASH='%s'\n" "$hash" >> "$env_file.tmp"
mv "$env_file.tmp" "$env_file"

echo "ADMIN_PASSWORD_HASH written to $env_file. Run 'make up' to restart the app with it."
