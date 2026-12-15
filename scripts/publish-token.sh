#!/usr/bin/env bash
# Stores the GitHub token the admin publishes with: asks for it (hidden), checks with the
# GitHub API that it can push to the repository, and writes it to the app's secret file.
# The token never appears in a command line: curl reads its header from stdin.
# Usage: scripts/publish-token.sh <owner/repo> <token file>
set -euo pipefail

repo="${1:?usage: $0 <owner/repo> <token file>}"
file="${2:?usage: $0 <owner/repo> <token file>}"

read -rsp "GitHub token for publishing (fine-grained, $repo only): " token; echo
if [[ ! "$token" =~ ^(github_pat_|ghp_)[A-Za-z0-9_]+$ ]]; then
  echo "That doesn't look like a GitHub token, nothing changed." >&2
  exit 1
fi

# permissions.push is true when the token may write contents to the repo.
push=$(printf 'Authorization: Bearer %s\n' "$token" \
  | curl -fsS -H @- -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/$repo" \
  | python3 -c 'import sys, json; print(json.load(sys.stdin).get("permissions", {}).get("push", False))') || {
  echo "GitHub rejected the token (or is unreachable), nothing changed." >&2
  exit 1
}
if [[ "$push" != "True" ]]; then
  echo "The token can't write to $repo (needs Contents: Read and write), nothing changed." >&2
  exit 1
fi

# 0640: you read and write it, your group (which the app container joins) only reads it.
umask 027
mkdir -p "$(dirname "$file")"
printf '%s\n' "$token" > "$file.part"
mv "$file.part" "$file" # never a half-written file
unset token
echo "Token written to $file."
