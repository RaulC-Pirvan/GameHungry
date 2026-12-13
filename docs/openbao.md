# OpenBao

Secrets manager for the local stack (phase 9). OpenBao is an open-source fork of
HashiCorp Vault: same concepts, the CLI is `bao` instead of `vault`, and the API keeps
Vault's names (for example the `X-Vault-Token` header).

## Running OpenBao (real mode, task 9.2)

    make openbao                          # start (compose profile "secrets"), http://localhost:8200
    make unseal                           # after EVERY start: type unseal keys until unsealed
    export BAO_TOKEN=...                  # a token, for the commands below (see "Tokens on the CLI")
    make bao c="status"                   # any bao command, run inside the container
    make logs s=openbao

- **Storage**: Raft (integrated storage) in the `openbao-data` volume. Everything in it is
  encrypted; without the unseal keys the volume is useless to whoever copies it.
- **Sealed on every start**: OpenBao knows where its data is, but not how to decrypt it.
  Unsealing gives it the keys, in memory only. The healthcheck reports `unhealthy` while sealed.
- **No TLS yet**: plain HTTP, reachable only from this machine (`127.0.0.1:8200`) and the
  compose network. The unseal keys and tokens travel over it, so it must stay local.
- **Web UI**: http://localhost:8200/ui (log in with a token).

### Seal and unseal, in short

Data is encrypted with an encryption key, which is itself encrypted with the **root key**.
`bao operator init` creates the root key and splits it with Shamir's secret sharing into
N **unseal keys**; any T of them (the threshold) rebuild it. The defaults are 5 keys and a
threshold of 3. Nobody, not even OpenBao, stores the root key: after a restart it has to be
rebuilt from T unseal keys again. `bao operator seal` throws it away on purpose (emergency stop).

After every PC or Docker restart, follow the runbook: [runbooks/restart.md](runbooks/restart.md)
(`make status`, then `make unseal`).

### One-time initialization

Run it yourself, in your own terminal; the output must not end up in any log or file:

    make bao c="operator init"            # optional: -key-shares=N -key-threshold=T

It prints the unseal keys and the **initial root token** exactly once. Save all of them in
the password manager right away, never in the repo, `.env` or shell history. Then:

    make unseal                           # T keys, one per hidden prompt

### Tokens on the CLI

The container holds no token. `make bao` and the scripts take `BAO_TOKEN` from your shell.
Day to day, log in as `admin` (see "Access" below); the token expires after 1 hour:

    source scripts/bao-login.sh           # hidden password prompt, exports BAO_TOKEN
    make bao c="token lookup"
    unset BAO_TOKEN                       # when done

To set a token by hand (for example the root token during setup), without leaving it in the
shell history: `read -rs BAO_TOKEN && export BAO_TOKEN`, paste, Enter (nothing is shown).

### Backup

    make openbao-snapshot                 # needs BAO_TOKEN exported; writes backups/openbao-<date>.snap

A Raft snapshot holds all data and is encrypted like the volume: restoring it
(`bao operator raft snapshot restore`) also needs the unseal keys. `backups/` is git-ignored.

## Secrets (task 9.3)

KV version 2 is mounted at `secret/`. Layout:

| Path | Fields | Used by |
|---|---|---|
| `secret/jenkins/admin` | `password` | Jenkins (JCasC), at startup |
| `secret/jenkins/github` | `username`, `token` | Jenkins, on every use: checkout, scans, commit statuses |
| `secret/jenkins/webhook` | `secret` | Jenkins, on every webhook: signature check |
| `secret/jenkins/discord` | `webhook_url` | Jenkins, after every main build: Discord notification (task 10.7) |

`jenkins/` holds Jenkins' own configuration secrets. Builds keep no static keys in KV: the deploy
gets temporary AWS keys from the AWS engine (`aws/creds/deploy`, task 9.7). Policies (task 9.4)
grant access per path, so the layout matters. Each secret
records its consumer in `custom_metadata.used_by`. `SMEE_URL` stays in `.env`: it is not
really secret (the webhook is signed) and the relay never talks to OpenBao.

The first values were imported once from `.env` (task 9.3). Since task 9.5 OpenBao is the only
source: Jenkins reads them at startup and `.env` no longer holds them.

### Everyday KV operations

    make bao c="kv list secret/jenkins"                            # paths, no values
    make bao c="kv metadata get secret/jenkins/github"             # versions, custom metadata
    make bao c="kv get -field=username secret/jenkins/github"      # one field
    make bao c="kv rollback -version=1 secret/jenkins/github"      # restore an old version as the newest
    make bao c="kv delete secret/jenkins/webhook"                  # soft delete: "kv undelete" brings it back
    make bao c="kv destroy -versions=1 secret/jenkins/webhook"     # permanent, for leaked values

Rotating a value (admin token exported): the new value is typed at a hidden prompt and sent
through stdin, never as `key=value` on the command line, which ends up in the shell history
and the process list. `kv patch` keeps the other fields of the secret.

    make secret-set p=jenkins/github f=token     # Jenkins uses it at once, no restart

Only `secret/jenkins/admin` is read at boot: after changing the admin password, run `make jenkins`.

### Audit log

Every request and response is logged as one JSON line on stdout (`make logs s=openbao`), with
secret values replaced by `hmac-sha256:...`: who (token, policies), what (operation, path),
when. OpenBao only accepts audit devices declared in `config.hcl`, not through the API. It is
fail-closed: if the audit device cannot write, OpenBao refuses requests. Docker rotates the
log (5 files of 10 MB).

## Access: policies and logins (task 9.4)

Policies live in Git, one file per policy in `deploy/openbao/policies/` (the file name is the
policy name). OpenBao denies everything that a policy does not allow.

| Policy | For | Allows |
|---|---|---|
| `jenkins` | the Jenkins controller (AppRole, task 9.5) | `read` on `secret/data/jenkins/*` and `aws/creds/deploy`; nothing else |
| `admin` | you, via `userpass` | secrets, policies, auth methods, engines, snapshots, capability checks |

Kept out of `admin` on purpose, root only: restoring a snapshot, rotating the encryption key,
raw storage access. Note that whoever writes policies or creates tokens can grant themselves
more: `admin` is trusted. Unlike root it is a named identity (`userpass-admin` in the audit
log) whose tokens expire and can be revoked.

Apply after any change to a policy file (root the first time, admin afterwards):

    make openbao-access

It writes the policies, enables `userpass`, creates the `admin` user (password at a hidden
prompt, min. 16 characters, stored only in the password manager; `RESET_ADMIN_PASSWORD=1` to
change it) and prints the capabilities of a temporary `jenkins` token on a few paths.

### Root token: revoked, generated only for emergencies

After `admin` works, the initial root token is revoked (`make bao c="token revoke -self"` with
the root token exported). `admin` cannot create root tokens. When root is really needed, or
when no token works at all (admin password lost), use the unseal keys (break glass):

1. In `deploy/openbao/config.hcl`, inside `listener "tcp"`, add
   `disable_unauthed_generate_root_endpoints = false`
2. `make openbao && make unseal`
3. `source scripts/openbao-break-glass.sh` (unseal keys at a hidden prompt; exports `BAO_TOKEN`)
4. Remove the line again, `make openbao && make unseal`
5. Do what needs root, then `make bao c="token revoke -self"`

Since OpenBao 2.5.3 the unauthenticated generate-root endpoints are closed by default
(anyone could cancel a running attempt) and the CLI's `operator generate-root` needs a root
token; the official advice is to open them only for the few minutes it takes. Recovery thus
needs both access to this machine (to change the config) and the unseal keys. The keys are the
last line: losing the admin password is fixable, losing the keys is not.

## Jenkins and OpenBao: AppRole and Vault credentials (tasks 9.5, 9.6)

Jenkins logs in with AppRole, the auth method meant for machines: a **role ID** (like a
user name, not secret) plus a **secret ID** (like a password). The login returns a `service`
token with the `jenkins` policy, valid 15 minutes and renewable up to 1 hour; the
`hashicorp-vault-plugin` logs in again when it expires. The secret ID itself does not expire.

    source scripts/bao-login.sh     # admin token
    make jenkins-approle            # role + new secret ID, old secret IDs destroyed
    make jenkins                    # recreate Jenkins so it uses the new secret ID

`make jenkins-approle` writes three git-ignored files (mode 600) in `deploy/jenkins/secrets/`,
which compose mounts as Docker secrets under `/run/secrets/`:

| File | Used for |
|---|---|
| `casc-vault.properties` (`CASC_VAULT_FILE`) | JCasC at boot: reads `${secret/jenkins/admin/password}` for the local admin user |
| `openbao-role-id`, `openbao-secret-id` | the `openbao-approle` credential (`${openbao_role_id}`: JCasC reads `/run/secrets/<name>`) |

Run it again to rotate the secret ID (e.g. after a leak): the old one stops working at once.

**Nothing secret is copied into Jenkins.** The GitHub token (`github-token`) and the webhook
secret (`github-webhook-secret`) are Vault credentials: Jenkins stores only their path in
OpenBao and reads the value each time a checkout, scan or webhook needs it. A value changed
with `make secret-set` is used right away, without a restart. The only secret stored in
Jenkins (`credentials.xml`, encrypted with Jenkins' key) is the AppRole login itself, the
"secret zero" every machine identity needs; its tokens expire after 15 minutes. Check:

    docker exec gamehungry-jenkins-1 grep -E "<(id|path)>" /var/jenkins_home/credentials.xml

**OpenBao must stay running and unsealed while Jenkins works**, not only at boot:
- at boot, `CASC_STRICT_SECRET_RESOLUTION=true` aborts startup when a secret cannot be read,
  instead of silently using empty strings (an empty admin password); `make jenkins` checks
  first that OpenBao is unsealed and the three files exist;
- at runtime, a sealed or stopped OpenBao makes checkouts and scans fail and webhooks get
  HTTP 500 (the event is refused, never accepted unchecked). Unseal, then re-run the build or
  wait for the next scan.

## AWS deploy credentials: the AWS secrets engine (task 9.7)

Instead of a long-lived AWS key, every deploy asks OpenBao for a fresh one:

    make bao c="read aws/creds/deploy"   # new keys each time, valid 15 minutes (AWS minimum for STS)

How it works:
- `infra/modules/deploy-access` (Terraform) creates an IAM user `<prefix>-openbao`, which may
  only assume the deploy role and rotate its own key, and the role `<prefix>-deploy`, which may
  only sync the site bucket (`s3:ListBucket`, `GetObject`, `PutObject`, `DeleteObject`).
- OpenBao holds the openbao user's key (`aws/config/root`) and, on each read of
  `aws/creds/deploy`, calls `sts:AssumeRole` on the deploy role. The returned keys expire on
  their own after 15 minutes; nothing has to clean them up.
- `rotate-root`: right after receiving its key, OpenBao replaces it with a new one and deletes
  the old one. The final key exists only inside OpenBao, which never returns the secret part.

Setup, once (and again after recreating the IAM user, with `NEW_ROOT_KEY=1`):

    make tf-apply                   # IAM user and role (Floci now, the real account in phase 13)
    source scripts/bao-login.sh
    make openbao-access             # policies: admin gets aws/*, jenkins gets aws/creds/deploy
    make aws-engine                 # engine, root key (via stdin) + rotation, deploy role, smoke test

Use: `make deploy-local` publishes `dist/` to the Floci bucket with temporary keys
(`scripts/with-deploy-creds.sh` runs any command with them, without printing them). The
`jenkins` policy may read `aws/creds/deploy`, but not the root config or roles. The pipeline's
Publish → Deploy stage (main only) reads it with `withVault`: new keys for every deploy, masked in
the log, gone after 15 minutes. Neither Jenkins nor the Jenkinsfile holds an AWS key (task 10.2).
In Floci IAM is not enforced, so the role's limits only take effect on real AWS (phase 13),
where only the endpoints change (`AWS_ENDPOINT_FOR_OPENBAO=` empty, a real admin `AWS_CLI`).

The plugin: since OpenBao 2.x the cloud engines are not built in. `deploy/openbao/Dockerfile`
copies the official `openbao-plugin-secrets-aws` binary into the image (both images pinned by
digest), so OpenBao never downloads anything at startup. `config.hcl` declares it with the
binary's SHA-256, which OpenBao checks before running it. To upgrade: new image digest in the
Dockerfile, new `version` and `sha256sum` in `config.hcl`, then `make openbao && make unseal`.

## Concepts

- **Secrets engine**: a plugin mounted at a path. Here KV version 2 at `secret/` (enabled in
  task 9.3). `bao secrets list` shows the mounts.
- **KV v2** keeps versions of every secret (10 by default) and separates data from metadata.
- **Token**: every request carries one. Each token has policies and a TTL, can be renewed
  until its max TTL, and can be revoked at once (its child tokens are revoked with it).
- **Policy**: what a token may do on which paths. The `default` policy allows almost
  nothing beyond managing the token itself; access to secrets is granted explicitly (task 9.4).

## CLI and API side by side

The `bao` CLI is a client for the HTTP API. `-output-curl-string` prints the request a
command would make, without running it.

| Action | CLI | API |
|---|---|---|
| Health (no token) | `bao status` | `GET /v1/sys/health` |
| List engines | `bao secrets list` | `GET /v1/sys/mounts` |
| Write a secret | `bao kv put secret/app key=value` | `POST /v1/secret/data/app` body `{"data":{"key":"value"}}` |
| Read latest | `bao kv get secret/app` | `GET /v1/secret/data/app` |
| Read a version | `bao kv get -version=1 secret/app` | `GET /v1/secret/data/app?version=1` |
| One field only | `bao kv get -field=key secret/app` | (filter the JSON: `.data.data.key`) |
| Versions, metadata | `bao kv metadata get secret/app` | `GET /v1/secret/metadata/app` |
| Create a token | `bao token create -policy=default -ttl=5m` | `POST /v1/auth/token/create` |
| Inspect own token | `bao token lookup` | `GET /v1/auth/token/lookup-self` |
| Revoke a token | `bao token revoke <token>` | `POST /v1/auth/token/revoke` |

KV v2 trap: the CLI path `secret/app` is `secret/data/app` (values) or
`secret/metadata/app` (versions) in the API.

API calls from this machine:

    curl -sS -H "X-Vault-Token: $BAO_TOKEN" http://localhost:8200/v1/secret/data/app

Without a token, or with a token whose policies do not cover the path, the answer is
`403 permission denied`.
