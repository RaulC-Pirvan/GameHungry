#!/usr/bin/env bash
# Emergency rollback (task 10.6): puts the site bucket back the way it was at a moment in time,
# using S3 versioning. No build needed. Runbook: docs/runbooks/rollback.md
# Usage: scripts/s3-restore.sh <bucket> <time, UTC, e.g. 2026-12-13T08:45:00Z> [--apply]
# Without --apply it only prints the plan. AWS: how to call the CLI (default "aws").
set -euo pipefail

bucket=${1:?usage: $0 <bucket> <time> [--apply]}
at=${2:?usage: $0 <bucket> <time> [--apply]}
apply=${3:-}
read -r -a AWS <<<"${AWS:-aws}"

# Every version and delete marker of every key (the CLI follows the pagination).
all=$("${AWS[@]}" s3api list-object-versions --bucket "$bucket" --output json)

# For each key: the state at <time> (newest version or delete marker not newer than it) vs. now.
#   restore <key> <versionId>  the object at <time> differs from the current one: copy it back
#   delete  <key>              the key did not exist at <time> (or was deleted): remove it
# Assets are restored first and pages deleted before assets, as in s3-publish.sh.
changes=$(jq -r --arg at "$at" '
  def ts: sub("\\.[0-9]+"; "") | sub("\\+00:00$"; "Z") | fromdateiso8601;  # AWS and Floci formats
  ($at | ts) as $t
  | [(.Versions // [])[] | . + {marker: false}] + [(.DeleteMarkers // [])[] | . + {marker: true}]
  | group_by(.Key)[]
  | (map(select(.IsLatest)) | first) as $now
  | (map(select((.LastModified | ts) <= $t)) | sort_by(.LastModified | ts) | last) as $then
  # Compared by ETag (content hash): a version copied back is new but has the same content.
  | if $then != null and ($then.marker | not) and ($now == null or $now.marker or $now.ETag != $then.ETag) then
      "restore \(.[0].Key) \($then.VersionId)"
    elif ($then == null or $then.marker) and $now != null and ($now.marker | not) then
      "delete \(.[0].Key)"
    else empty end
' <<<"$all")

# Order: restored assets, restored pages, deleted pages, deleted assets.
pick() { grep "^$1 " <<<"$changes" | { if [ "$2" = assets ]; then grep " static/"; else grep -v " static/"; fi; } | sort || true; }
plan=$( { pick restore assets; pick restore pages; pick delete pages; pick delete assets; } | grep . || true)

if [ -z "$plan" ]; then
  echo "s3://$bucket already matches $at: nothing to do"
  exit 0
fi
echo "plan to put s3://$bucket back to $at:"
sed 's/^/  /' <<<"$plan"
if [ "$apply" != --apply ]; then
  echo "dry run: nothing changed (add --apply to do it)"
  exit 0
fi

# Copying an old version makes it the newest one again, with its own Cache-Control and
# Content-Type (metadata is copied). Nothing is lost: the bad versions stay in the history.
while read -r action key version; do
  case $action in
    restore) "${AWS[@]}" s3api copy-object --bucket "$bucket" --key "$key" \
               --copy-source "$bucket/$key?versionId=$version" --output text --query 'VersionId' >/dev/null ;;
    delete) "${AWS[@]}" s3api delete-object --bucket "$bucket" --key "$key" >/dev/null ;;
  esac
  echo "  done: $action $key"
done <<<"$plan"
echo "s3://$bucket restored to $at; next: invalidate the CDN and smoke test"
