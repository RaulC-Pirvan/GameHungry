# Infrastructure (Terraform)

- `modules/site/` – S3 buckets for the static site and media. Reusable.
- `modules/cdn/` – CloudFront in front of the site bucket (minimal; completed in phase 14).
- `modules/deploy-access/` – IAM user for OpenBao and the `deploy` role (sync + invalidate).
- `envs/local/` – all of the above in Floci (local AWS emulator).
- `envs/prod/` – the same modules on real AWS (phases 13–14).

Run Terraform from an environment folder:

    cd infra/envs/local
    terraform init
    terraform plan
    terraform apply

## CI builds: Docker-in-Docker

Jenkins runs build steps in containers through a separate `docker:dind` daemon,
not the host's Docker socket.

- Why: build containers can't see or stop the local stack (app, Floci); separate
  image cache; TLS between Jenkins and the daemon.
- Trade-off: the dind container runs `privileged`. It isolates builds from the
  local stack, but it is not a hard security boundary. Acceptable here: Jenkins is
  local-only and runs only this repository's pipelines.
- Rejected: mounting /var/run/docker.sock, which gives every pipeline root-level
  control of the host.
- Networking: containers started by dind live on dind's own bridge network and can't
  resolve compose services. A stage that must reach one (the Deploy stage talks to
  `floci:4566`) runs with `--network host`, i.e. in the dind container's network, which
  is on the compose network.
## CI triggers: GitHub webhook via smee.io

GitHub sends a webhook on every push and pull request; builds start within seconds.
Jenkins is local-only, so the webhook goes through [smee.io](https://smee.io), a free relay:

    GitHub --webhook--> smee.io channel <--outgoing connection-- smee (compose) --> Jenkins /github-webhook/

- No port is opened to the internet and no domain or account is needed. The channel URL
  never changes, so nothing has to be updated after a restart.
- Every event is signed with the webhook secret (HMAC SHA-256, stored in OpenBao at
  `secret/jenkins/webhook`); Jenkins rejects events without a valid signature, so knowing
  the channel URL is not enough to trigger builds.
- Trade-off: anyone with the channel URL can read the events. Acceptable for a public repo,
  whose events are public anyway.
- Fallback: Jenkins also scans the repository every 30 minutes, in case an event is lost
  (for example, while the relay or Jenkins is down).

One-time setup:

1. Open https://smee.io/new and put the channel URL in `.env` as `SMEE_URL`.
2. Generate a secret (`openssl rand -hex 32`) and store it in OpenBao:
   `make secret-set p=jenkins/webhook f=secret` (see `docs/openbao.md`).
3. GitHub repo → Settings → Webhooks → Add webhook: Payload URL = `SMEE_URL`, content type
   `application/json`, Secret = the same value, events: Pushes and Pull requests.
4. `make jenkins` (rebuilds Jenkins and starts the relay).

Check: the smee channel page shows each delivery; GitHub shows them under the webhook's
"Recent Deliveries"; `make logs s=smee` shows the forwards to Jenkins.

## Local Docker registry

Every green build of `main` pushes its scanned image to a local registry
(`registry:3`, compose service `registry`, started by `make jenkins`):

    registry:5000/gamehungry:<12-char commit>     # as Jenkins/dind push it
    localhost:5000/gamehungry:<12-char commit>    # the same image, pulled from this machine

- Only `main` is pushed: a PR build tests a temporary merge commit that never lands as such.
- The tag is the commit, never `latest`; the build log also prints the image digest.
- Plain HTTP and no authentication: reachable only from the compose network and
  `127.0.0.1`. The dind daemon allows HTTP for it with `--insecure-registry=registry:5000`
  (Docker allows HTTP only for localhost by default).
- `make registry-ls` lists the tags.
- Deleting is two steps: `DELETE /v2/<repo>/manifests/<digest>` removes the reference,
  then `registry garbage-collect --delete-untagged /etc/distribution/config.yml`
  (inside the container) frees the disk space.

## Publishing: S3 sync and Cache-Control

`scripts/s3-publish.sh` uploads `dist/` to the site bucket. The Jenkins Deploy stage (main only),
`make deploy-local` and `make publish-local` all use it, so the rules live in one place.

| Files | Cache-Control | Why |
|---|---|---|
| `static/*` (CSS, JS, fonts) | `public, max-age=31536000, immutable` | Their URL changes when their content does: pages link `/static/style.css?v=<hash>` (the `asset` template function); font files are renamed when replaced |
| Everything else (HTML, `feed.xml`, `sitemap.xml`, `robots.txt`) | `public, max-age=300, must-revalidate` | Same URL, new content on every deploy: browsers re-check after 5 minutes |

- Order: assets first (new pages never point to missing files), then pages with `--delete`
  (removed reviews disappear), then stale assets are deleted.
- `s3 sync` compares size and modification time. CI regenerates every file, so every deploy
  uploads the whole (small) site and refreshes every object's metadata.

After the sync, `scripts/cdn-invalidate.sh` invalidates `/*` on the distribution and waits
until every edge location dropped its copy (task 10.4):

- The distribution is found by its comment (`gamehungry-local-site`), so its ID is never hardcoded.
- `/*` counts as one path: AWS bills invalidations per path, the first 1000 per month are free.
- The cache policy `UseOriginCacheControlHeaders-QueryStrings` keeps each object as long as its
  Cache-Control says and keys on the query string, so `style.css?v=<new hash>` is a new object.
  (The usual `CachingOptimized` ignores query strings and would serve the old CSS.)
- The deploy role may invalidate only this distribution; it may list distributions to find it.

## Smoke test after a deploy

`scripts/smoke-test.sh` requests the site through the CDN like a visitor, with no credentials, and
fails the build if anything is off (task 10.5). It runs as the last Publish stage and at the end of
`make publish-local` / `make deploy-local` (alone: `make smoke-local`).

- Pages: `/` and every URL in `sitemap.xml` (new reviews are covered automatically): 200,
  `text/html`, a `<title>`, the 5-minute cache.
- Feeds: `sitemap.xml`, `feed.xml`, `robots.txt`.
- Assets: the versioned CSS and JS the home page links, and the fonts the CSS loads: 200, `immutable`.
- A path that does not exist must be a 404: a CDN answering 200 to everything would hide missing pages.
- Floci serves the distribution when the `Host` header names it (`http://floci:4566` +
  `Host: <id>.cloudfront.net`). On AWS the script gets `https://<domain>` and no Host.
- Retries only network errors and 5xx, for edges still refreshing right after the invalidation.

## Rollback

Two ways back after a bad deploy: revert in Git (normal, the usual pipeline) or restore the
previous S3 object versions (emergency, no build; tested on Floci). See [docs/runbooks/rollback.md](../docs/runbooks/rollback.md).

## Notifications

Every main build (a deploy) posts its result to a Discord channel (task 10.7): green deployed, yellow
unstable, red failed, grey aborted, with the commit subject, a link to the commit and to the build, and
the duration. PR and branch builds stay quiet; their status is on GitHub.

- The webhook URL is a secret (anyone with it can post): OpenBao `secret/jenkins/discord`
  (`webhook_url`), a Vault credential `discord-webhook` in Jenkins, read on every use.
- Set or rotate it: `make secret-set p=jenkins/discord f=webhook_url`, test it: `make discord-test`.
- A failed notification only logs a warning; it never changes the build result.
