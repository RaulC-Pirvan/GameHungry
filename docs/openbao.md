# OpenBao

Secrets manager for the local stack (phase 9). OpenBao is an open-source fork of
HashiCorp Vault: same concepts, the CLI is `bao` instead of `vault`, and the API keeps
Vault's names (for example the `X-Vault-Token` header).

## Dev mode (task 9.1)

    make openbao                          # start (compose profile "secrets"), http://localhost:8200
    make bao c="status"                   # any bao command, run inside the container
    make logs s=openbao

Dev mode is for learning only:

- **In-memory storage**: every secret is lost when the container restarts.
- **Already initialized and unsealed**, with a single unseal key.
- **Fixed root token** (`BAO_DEV_ROOT_TOKEN_ID` in `.env`); the CLI in the container is
  logged in with it. Root can do everything, so it is never used like this in real mode.
- **No TLS**: plain HTTP, reachable only from this machine (`127.0.0.1:8200`).

Real mode with persistent storage, `bao operator init` and unsealing comes in task 9.2.

## Concepts

- **Secrets engine**: a plugin mounted at a path. Dev mode mounts KV version 2 at `secret/`.
  `bao secrets list` shows the mounts.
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

    curl -sS -H "X-Vault-Token: $BAO_DEV_ROOT_TOKEN_ID" http://localhost:8200/v1/secret/data/app

Without a token, or with a token whose policies do not cover the path, the answer is
`403 permission denied`.
