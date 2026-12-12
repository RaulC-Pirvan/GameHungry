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

### One-time initialization

Run it yourself, in your own terminal; the output must not end up in any log or file:

    make bao c="operator init"            # optional: -key-shares=N -key-threshold=T

It prints the unseal keys and the **initial root token** exactly once. Save all of them in
the password manager right away, never in the repo, `.env` or shell history. Then:

    make unseal                           # T keys, one per hidden prompt

### Tokens on the CLI

The container has no token. `make bao` passes `BAO_TOKEN` from your shell, so set it without
leaving it in the shell history, and unset it when done:

    read -rs BAO_TOKEN && export BAO_TOKEN    # paste the token; nothing is shown
    make bao c="token lookup"
    unset BAO_TOKEN

The root token can do everything. Use it only for the initial setup; once policies and an
admin login exist (task 9.4), it is revoked and generated again only for emergencies
(`bao operator generate-root`, which needs the unseal keys).

### Backup

    make openbao-snapshot                 # needs BAO_TOKEN exported; writes backups/openbao-<date>.snap

A Raft snapshot holds all data and is encrypted like the volume: restoring it
(`bao operator raft snapshot restore`) also needs the unseal keys. `backups/` is git-ignored.

## Secrets (task 9.3)

KV version 2 is mounted at `secret/`. Layout:

| Path | Fields | Used by |
|---|---|---|
| `secret/jenkins/admin` | `password` | Jenkins (JCasC), at startup |
| `secret/jenkins/github` | `username`, `token` | Jenkins (JCasC): checkout, scans, commit statuses |
| `secret/jenkins/webhook` | `secret` | Jenkins (JCasC): webhook signature check |
| `secret/ci/aws-local` | `access_key_id`, `secret_access_key`, `region` | pipeline, publishing to Floci |

`jenkins/` holds Jenkins' own configuration secrets, `ci/` the secrets a build asks for in a
single stage. Policies (task 9.4) grant access per path, so the split matters. Each secret
records its consumer in `custom_metadata.used_by`. `SMEE_URL` stays in `.env`: it is not
really secret (the webhook is signed) and the relay never talks to OpenBao.

First import, from `.env` and the `floci` AWS profile (values go through stdin, never as
command arguments, and are never printed):

    read -rs BAO_TOKEN && export BAO_TOKEN
    make openbao-import

Until Jenkins reads from OpenBao (task 9.5), `.env` still feeds Jenkins: a changed value must
be updated in both places. After 9.5 the values leave `.env` and OpenBao is the only source.

### Everyday KV operations

    make bao c="kv list secret/jenkins"                            # paths, no values
    make bao c="kv metadata get secret/jenkins/github"             # versions, custom metadata
    make bao c="kv get -field=username secret/jenkins/github"      # one field
    make bao c="kv rollback -version=1 secret/jenkins/github"      # restore an old version as the newest
    make bao c="kv delete secret/ci/aws-local"                     # soft delete: "kv undelete" brings it back
    make bao c="kv destroy -versions=1 secret/ci/aws-local"        # permanent, for leaked values

Rotating a value: write the new one with stdin (`printf %s "$NEW" | ... kv patch ... token=-`
inside the container, as `scripts/openbao-import-env.sh` does), never as `key=value` on the
command line, which ends up in the shell history and the process list.

### Audit log

Every request and response is logged as one JSON line on stdout (`make logs s=openbao`), with
secret values replaced by `hmac-sha256:...`: who (token, policies), what (operation, path),
when. OpenBao only accepts audit devices declared in `config.hcl`, not through the API. It is
fail-closed: if the audit device cannot write, OpenBao refuses requests. Docker rotates the
log (5 files of 10 MB).

## Concepts

- **Secrets engine**: a plugin mounted at a path. Here KV version 2 at `secret/` (enabled by
  `make openbao-import`). `bao secrets list` shows the mounts.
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
