#!/bin/sh
# Invalidates the site's CloudFront cache after a sync and waits until it is done (task 10.4).
# Usage: scripts/cdn-invalidate.sh <distribution comment>   e.g. gamehungry-local-site
# AWS: how to call the CLI (default "aws"); credentials, region and endpoint from the environment.
set -eu

name=${1:?usage: $0 <distribution comment>}
AWS=${AWS:-aws}

# Looked up by comment, so the ID is never hardcoded (it changes if the distribution is recreated).
id=$($AWS cloudfront list-distributions --output text \
  --query "DistributionList.Items[?Comment=='$name'].Id | [0]")
if [ -z "$id" ] || [ "$id" = None ]; then
  echo "no CloudFront distribution with comment '$name'" >&2
  exit 1
fi

# "/*" counts as one path (AWS bills invalidations per path, 1000 free per month). It also covers
# the versioned assets, which is harmless: their new URLs are not cached anywhere yet.
# CALLER_REF (CI: the build tag): on AWS a retry with the same reference reuses its invalidation
# instead of adding one. Floci ignores it and always creates a new one.
inv=$($AWS cloudfront create-invalidation --distribution-id "$id" --output text --query Invalidation.Id \
  --invalidation-batch "Paths={Quantity=1,Items=[/*]},CallerReference=${CALLER_REF:-deploy-$(date +%s)}")
echo "invalidation $inv on $id started"

# Done means every edge location dropped its copy: visitors get the new pages from now on.
$AWS cloudfront wait invalidation-completed --distribution-id "$id" --id "$inv"
echo "invalidation $inv completed"
