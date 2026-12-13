#!/bin/sh
# Smoke test after a deploy (task 10.5): requests the site through the CDN like a visitor and
# fails if a main page, asset or feed does not answer as expected. Needs only curl, no credentials.
# Usage: scripts/smoke-test.sh <base-url> [host]
#   real CDN: scripts/smoke-test.sh https://d123.cloudfront.net
#   Floci:    scripts/smoke-test.sh http://floci:4566 d123.cloudfront.net   (Host header selects the CDN)
set -eu

base=${1:?usage: $0 <base-url> [host]}
base=${base%/}
host=${2:-}
tmp=$(mktemp -d)
trap 'rm -r "$tmp"' EXIT
failed=0

# fetch <path>: body into $tmp/body, prints "<status> <content-type>|<cache-control>".
# Retries only network errors and 5xx (an edge may still be refreshing right after the invalidation).
fetch() {
  if [ -n "$host" ]; then set -- -H "Host: $host" "$base$1"; else set -- "$base$1"; fi
  curl -sS --max-time 10 --retry 3 --retry-delay 2 -o "$tmp/body" \
    -w '%{http_code} %{content_type}|%header{cache-control}' "$@" || echo "000 |"
}

# check <path> <status> <content-type prefix> <cache-control part> [text the body must contain]
check() {
  path=$1 want_status=$2 want_type=$3 want_cache=$4 want_text=${5:-}
  result=$(fetch "$path")
  status=${result%% *} rest=${result#* }
  type=${rest%%|*} cache=${rest#*|}
  problem=
  [ "$status" = "$want_status" ] || problem="status $status, want $want_status"
  if [ -z "$problem" ] && [ "$want_status" = 200 ]; then
    case "$type" in "$want_type"*) ;; *) problem="content-type '$type', want $want_type" ;; esac
    case "$cache" in *"$want_cache"*) ;; *) [ -n "$problem" ] || problem="cache-control '$cache', want $want_cache" ;; esac
    if [ -z "$problem" ] && [ -n "$want_text" ] && ! grep -q "$want_text" "$tmp/body"; then
      problem="body has no $want_text"
    fi
  fi
  if [ -z "$problem" ]; then
    printf '  \033[32mOK\033[0m    %s  %s\n' "$status" "$path"
  else
    printf '  \033[31mFAIL\033[0m  %s  %s: %s\n' "$status" "$path" "$problem"
    failed=1
  fi
}

PAGE='max-age=300'  # pages and feeds: short cache (task 10.3)
ASSET='immutable'   # static files: long cache

echo "smoke test: $base${host:+ (Host: $host)}"

# 1. Pages: the home page plus every URL in the sitemap, so new reviews are covered automatically.
check / 200 text/html "$PAGE" '<title>'
cp "$tmp/body" "$tmp/home.html"
check /sitemap.xml 200 '' "$PAGE" '<urlset'
paths=$(grep -o '<loc>[^<]*</loc>' "$tmp/body" | sed 's#<loc>[a-z]*://[^/]*##; s#</loc>##' | sort -u)
for p in $paths; do
  [ "$p" = / ] || check "$p" 200 text/html "$PAGE" '<title>'
done

# 2. Feeds.
check /feed.xml 200 '' "$PAGE" '<rss'
check /robots.txt 200 text/plain "$PAGE" 'Sitemap'

# 3. Assets the home page links (versioned URLs), and the fonts the stylesheet loads.
# A home page that links no stylesheet is broken even if it answers 200 (and would skip these checks).
if ! grep -qE '/static/style\.css\?v=[0-9a-f]+' "$tmp/home.html"; then
  printf '  \033[31mFAIL\033[0m  ---  /: links no versioned /static/style.css\n'
  failed=1
fi
for a in $(grep -oE '/static/[^"?]+\?v=[0-9a-f]+' "$tmp/home.html" | sort -u); do
  check "$a" 200 '' "$ASSET"
  case "$a" in
    *.css*) for f in $(grep -oE 'url\("?/static/[^")]+' "$tmp/body" | sed 's#url("\{0,1\}##' | sort -u); do
              check "$f" 200 '' "$ASSET"
            done ;;
  esac
done

# 4. A page that doesn't exist must be a 404: a CDN answering 200 to everything would hide missing pages.
check "/smoke-test-missing-$(date +%s)/" 404 '' ''

if [ "$failed" -ne 0 ]; then
  echo "smoke test FAILED"
  exit 1
fi
echo "smoke test passed"
