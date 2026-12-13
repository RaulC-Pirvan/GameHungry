#!/bin/sh
# Syncs the generated site to its bucket with the right Cache-Control (task 10.3).
# Usage: scripts/s3-publish.sh <dir> <bucket>
# AWS: how to call the CLI (default "aws"), e.g. AWS="aws --profile floci". Credentials, region
# and endpoint come from the environment. POSIX sh: it also runs in the aws-cli image in CI.
set -eu

dir=${1:?usage: $0 <dir> <bucket>}
bucket=${2:?usage: $0 <dir> <bucket>}
AWS=${AWS:-aws}

# Versioned in the URL (/static/style.css?v=<hash>) or renamed when changed (fonts): a year, never revalidated.
LONG='public, max-age=31536000, immutable'
# HTML, feed, sitemap, robots: the same URL gets new content on every deploy, so browsers re-check
# after 5 minutes. (The CDN copy is refreshed by the invalidation in task 10.4.)
SHORT='public, max-age=300, must-revalidate'

# Order matters: assets first, so new pages never point to files that are not there yet;
# stale assets are deleted last, once no new page refers to them.

echo "1/3 static assets (cache 1 year)"
$AWS s3 sync "$dir/static" "s3://$bucket/static" --cache-control "$LONG" --no-progress

echo "2/3 pages and feeds (cache 5 minutes), deleting removed pages"
$AWS s3 sync "$dir" "s3://$bucket" --exclude 'static/*' --cache-control "$SHORT" --delete --no-progress

echo "3/3 deleting removed static assets"
$AWS s3 sync "$dir/static" "s3://$bucket/static" --cache-control "$LONG" --delete --no-progress

echo "published $(find "$dir" -type f | wc -l | tr -d ' ') files to s3://$bucket"
