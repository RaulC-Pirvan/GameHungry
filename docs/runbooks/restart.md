# Runbook: after a PC restart (unseal OpenBao)

Use this after anything that stops Docker: a PC restart, a Docker Desktop restart, `wsl --shutdown`,
or recreating OpenBao (`make openbao`). It takes about 3 minutes.

## Why there is anything to do

OpenBao keeps its data encrypted and **always starts sealed**: until 2 of the 3 unseal keys are
entered, it can't decrypt anything. Nothing on this machine holds the keys on purpose, so no
script can unseal it automatically.

Everything else comes back on its own (`restart: unless-stopped`), but Jenkins depends on
OpenBao:

| Service | After the restart, by itself | Needs you |
|---|---|---|
| OpenBao | running, **sealed** | `make unseal` |
| Jenkins | **restart loop**: at boot it can't read its secrets, exits, and Docker restarts it (waiting longer each time, up to 1 minute). This is on purpose (fail closed). | nothing, after the unseal |
| smee, registry, dind, Floci, app | running | nothing |

Services that weren't running before (for example Jenkins, if you never started it) stay stopped.

## Steps

1. **Docker.** Start Docker Desktop if it isn't running, then in WSL, in `~/GameHungry`:

       make status

   Expected now: `openbao  running but SEALED` and `jenkins  not up (... restarts): waits for OpenBao`.
   If OpenBao is `not running`, start it first: `make openbao`.

2. **Unseal.** Have 2 of the 3 unseal keys ready (password manager). Then:

       make unseal

   Paste one key at the hidden prompt and press Enter. `Unseal Progress 1/2` is printed. Paste
   the second key. The loop stops when `Sealed` is `false`. Nothing you type is echoed or saved.

3. **Wait for Jenkins** (1–2 minutes: the next retry plus about a minute to boot):

       make status

   Repeat until `jenkins  OK`. To restart it immediately instead of waiting for the retry:
   `docker restart gamehungry-jenkins-1`.

4. **Catch up on missed GitHub events.** Webhooks that arrived while OpenBao was sealed were
   refused (HTTP 500 in smee's log), and GitHub doesn't send them again. The repository scan
   catches up within 30 minutes. To do it now: Jenkins → GameHungry → **Scan Repository Now**.

5. **Done** when `make status` exits without `TODO` lines.

## If something goes wrong

| Symptom | Cause and fix |
|---|---|
| `make unseal`: `Error ... connection refused` / `service "openbao" is not running` | OpenBao isn't running: `make openbao`, then `make unseal` |
| A key was mistyped (not a valid key at all) | `make unseal` stops with an error. Run it again; the progress is kept. To start over: `make bao c="operator unseal -reset"` |
| An error after the second key, and `Unseal Progress` is back to 0 | Both keys looked valid but don't combine: one is wrong, or they come from different initializations. Run `make unseal` again with keys from the same set |
| Jenkins still `not up` minutes after the unseal | `make logs s=jenkins`. `Could not authenticate` / `invalid role or secret ID` means the AppRole secret ID is no longer valid: `source scripts/bao-login.sh && make jenkins-approle && make jenkins` |
| Jenkins `OK`, but checkouts fail with `could not read from vault` | OpenBao was sealed again (for example, restarted): `make status`, then `make unseal` |
| `make status`: `docker not reachable` | Docker Desktop isn't running, or WSL integration is off for this distro (Docker Desktop → Settings → Resources → WSL integration) |

## Never

- Write unseal keys to a file, `.env`, a script or the shell history to "save time". Anyone with
  2 keys and the `openbao-data` volume can read every secret.
- Disable `CASC_STRICT_SECRET_RESOLUTION` to get Jenkins up without OpenBao: it would start
  with an empty admin password and an empty webhook secret.
- Run `docker compose down -v` or `docker volume rm gamehungry_openbao-data`: that deletes all
  secrets. Restore needs a snapshot (`make openbao-snapshot`, see [openbao.md](../openbao.md#backup)).

## Losing the keys

Keys can't be recovered and OpenBao can't be unsealed without them. The secrets are lost. The
way back is a new `bao operator init`, then filling in the secrets again. Keep the 3 keys in
separate places, as in [openbao.md](../openbao.md#one-time-initialization).
