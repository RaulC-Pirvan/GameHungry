# Infrastructure (Terraform)

- `modules/site/` – S3 buckets for the static site and media. Reusable.
- `envs/local/` – the site module created in Floci (local AWS emulator).
- `envs/prod/` – the site module on real AWS, plus CloudFront (phase 14).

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
