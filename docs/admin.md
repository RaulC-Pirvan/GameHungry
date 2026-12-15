# Admin UI

`blog serve` (the `app` service, http://localhost:8080) serves the preview on `/` and the
admin on `/admin/`. The admin is never part of the generated site.

Both work on the admin's **own Git clone** of this repository (a Docker volume), not on
your checkout: see [Publishing](#publishing). Edit by hand in your checkout and push as
usual; edit in the admin and Publish. Each side sees the other's work after a pull.

## Setting the password

```
make admin-password   # hidden prompt, twice; writes ADMIN_PASSWORD_HASH='<bcrypt hash>' to .env
make up               # recreates the app with the new hash
```

The script pipes the password into `blog hash-password` inside the app image, so the
password never appears in a command line, the shell history or a file. Only the bcrypt
hash (cost 12) is stored. Keep the single quotes in `.env`: the hash contains `$`.

Without `ADMIN_PASSWORD_HASH` the server still starts (the preview works), logs a
warning and the login page says the admin is disabled. A malformed hash stops startup.

## Who can reach it

Only this machine. Four layers, each covering a different path:

| Path | Blocked by |
|---|---|
| Another device on the LAN / Wi-Fi | the port is published as `127.0.0.1:8080:8080`; without the address Docker would publish it on every interface |
| `make run` (no Docker) | `blog serve` listens on `127.0.0.1:8080` by default; only the image passes `-addr :8080`, where "all interfaces" means the container's own |
| Other containers, above all CI builds (pull request code, the repo is public) | the `app` service is only on the `admin` network, shared with Floci (media bucket) alone; Jenkins, `docker:dind` and its build containers are on `default` and can't even resolve `app` |
| A web page in your own browser (DNS rebinding: its domain made to resolve to 127.0.0.1) | the server only answers for `localhost`, `127.0.0.1`, `[::1]` and the names in `ALLOWED_HOSTS`; any other `Host` gets `421 Misdirected Request` |

`deploy/compose_test.go` (part of `go test ./...`, so of CI) fails if a published port isn't
bound to `127.0.0.1` or if `app` shares a network with anything but Floci.

**Later, from other devices: Tailscale.** The plan is `tailscale serve` on this machine:
it accepts connections from your tailnet only, terminates HTTPS with a `*.ts.net`
certificate and proxies to `127.0.0.1:8080`, so nothing above changes. Two things to do
then: add the machine's tailnet name to `ALLOWED_HOSTS` in `.env` (e.g.
`ALLOWED_HOSTS=laptop.tail1234.ts.net`), and make the session cookie `Secure` behind the
proxy (today it is `Secure` only when Go itself serves TLS).

## How login is protected

| Concern | Measure |
|---|---|
| Password storage | bcrypt hash only, cost 12; passwords of 12 to 72 bytes |
| Brute force | 5 failed logins per IP, then `429` with `Retry-After` until the 15-minute window ends; blocked attempts never reach bcrypt |
| Session | random 128-bit token in memory, 8 hours from login, new token on every login; a restart logs you out |
| Cookie | `gamehungry_admin`, `HttpOnly`, `SameSite=Strict`, `Path=/admin/`, `Secure` when served over HTTPS |
| CSRF | Go's `http.CrossOriginProtection` rejects cross-origin POSTs (`Sec-Fetch-Site` / `Origin`), and every logged-in form carries a per-session token checked in constant time |
| Other headers | `Cache-Control: no-store`, `X-Robots-Tag: noindex`, `nosniff`, `Referrer-Policy: same-origin`, CSP with `frame-ancestors 'none'` |

Failed and successful logins are logged (`admin: failed login`, `admin: login`) with the client IP.

## Pages

| Page | URL |
|---|---|
| Review list (drafts and published) | `/admin/` |
| New review | `/admin/reviews/new` |
| Edit a review | `/admin/reviews/<slug>/edit` |
| Delete a review (confirmation first) | `/admin/reviews/<slug>/delete` |

The form has every frontmatter field from [content-format.md](content-format.md) and a
Markdown textarea with a small toolbar (bold, italic, heading, link, list, quote, code;
Ctrl+B / Ctrl+I / Ctrl+K) and a word count. The slug of an existing review comes from the
URL and can't be changed in the form.

### Saving

**Save** checks the review with the same rules as the generator and lists every problem at
once (422, typed text kept). A valid review is written to `content/reviews/<slug>.md` in
the hand-written format (`content.Review.Marshal`): fields in the order of
[content-format.md](content-format.md), strings in double quotes, platforms inline, pros and
cons one per line, a blank line, the body, one final newline. Opening and saving a review
without changes rewrites the same bytes.

- The written text is parsed and validated again before it touches the disk.
- Writes are atomic: a temp file in the same folder, `fsync`, then `rename`. A new review is
  `link`ed instead, which fails if the file exists, so it never replaces another review.
- The edit form carries the SHA-256 of the file it was opened from. If the file changed on
  disk since (an editor, `git pull`, another tab), Save answers 409 and keeps your text
  instead of overwriting the other change.
- After saving, the browser is redirected to the edit page (refresh doesn't post again).
  The next Publish commits the file.

### Live preview

Next to the form, the review is rendered by the server with the **public** review template
(the same `site.Site` the preview and the generator use), half a second after you stop
typing. `web/admin/preview.js` posts the form to `POST /admin/reviews/preview` into an
iframe and keeps your scroll position. Half-written forms preview too; problems are listed
by "Save". Without JavaScript the "Preview" button opens the same page in a new tab.

The preview response is the only admin page that may be framed, and only by the admin
itself: its CSP has `frame-ancestors 'self'` (instead of `'none'`), allows the
`youtube-nocookie.com` embed, and allows the public layout's inline theme script by its
SHA-256 hash (computed from `web/templates/base.html` at startup), never `'unsafe-inline'`.

### Deleting

"Delete" on the list opens a confirmation page (title, file, status, date); only its POST,
with the CSRF token, deletes. The file is removed from `content/reviews/` right away; the
next **Publish** commits the deletion, so committed versions stay recoverable from Git.
Before that, **Discard** under "Unpublished changes" brings the file back. A review that
was never committed is gone for good.

### Images

The Media section of the form uploads images to the media bucket (`gamehungry-local-media`
in Floci, created by `make tf-apply`) with `POST /admin/media`; `media.js` sends it with
`fetch`, so a half-written review is not lost. Each image can then be used as the hero or
inserted into the Markdown as `![name](/media/...)`.

| Check | Rule |
|---|---|
| Type | detected from the file's bytes (`http.DetectContentType`), not its name or the browser's header: JPEG, PNG or WebP only |
| Real image | the header must decode (`image.DecodeConfig`, WebP via `golang.org/x/image`) |
| Size | at most 10 MiB (413 above the request limit) |
| Dimensions | at most 8000 px on a side |
| Pixels | at most 25 megapixels (decoding needs ~4 bytes a pixel) |

**Resizing and WebP (11.8).** Each upload is decoded once (one at a time, to bound memory)
and stored as the untouched original plus WebP variants (quality 80, Catmull-Rom downscale)
at 480, 960, 1440 and 1920 px wide, never wider than the original:

    my-game/hero-shot-<hash>.png         original, kept so variants can be remade later
    my-game/hero-shot-<hash>-480.webp
    my-game/hero-shot-<hash>-960.webp
    my-game/hero-shot-<hash>-1440.webp
    my-game/hero-shot-<hash>-1920.webp   largest: the path the review uses

The hash is of the original's bytes, so keys never change and objects get
`Cache-Control: public, max-age=31536000, immutable`. From the largest variant's path alone
`internal/mediapath` derives the `srcset`; the hero (`srcset` template function) and
Markdown images (a goldmark AST transformer) get `srcset` and
`sizes="(max-width: 760px) 100vw, 760px"`, and Markdown images also `loading="lazy"`.
Other image paths are left as they are. A 2560×1440 PNG screenshot of ~1 MB becomes
40 KB (480 px) to 230 KB (1920 px).

The encoder is `github.com/gen2brain/webp` (libwebp compiled to WASM and transpiled to Go):
no cgo. It must be built with `-tags nodynamic`, otherwise its optional system-libwebp loader
(purego) makes the binary dynamically linked and it can't start on distroless. The Makefile
(`GOFLAGS`), the Dockerfile and the Jenkinsfile set the tag, and the Dockerfile runs the
binary inside the distroless stage so a non-static build fails at `docker build`.

`blog serve` serves `/media/<key>` (only keys of those two shapes) so the previews show
them; the public site will get them through the CDN in a later phase.

Configuration (compose sets it for the `app` service): `MEDIA_BUCKET`,
`MEDIA_S3_ENDPOINT` (Floci; empty for real AWS) and the standard `AWS_*` variables.
Floci does not check credentials, so compose passes dummy ones; production will need a
role allowed only `s3:PutObject`/`s3:ListBucket`/`s3:GetObject` on the media bucket.
Without `MEDIA_BUCKET` uploads are off and the form says so.

## Publishing

**Publish** = `git pull` → commit → push, as a pull request; the rest is CI:

```
admin clone ──push──▶ branch content/publish ──PR──▶ Jenkins checks ──green──▶ auto-merge (squash) ──▶ main build deploys
```

`main` is protected by the `protect-main` ruleset (pull request and the Jenkins check
required, no bypass), so the admin can't push to it either: it goes through a pull request
like any other change, and the site is only built from what passed CI.

### The clone

On its first start `blog serve` clones `PUBLISH_REPO` (only `main`) into the `content-repo`
volume at `/srv/repo` and serves `/srv/repo/content`; later starts reuse it and pull.
Git runs in-process with [go-git](https://github.com/go-git/go-git) (no `git` binary, so
the image stays distroless). The clone is the admin's: your checkout can be on any
branch, with any uncommitted work, and is never touched.

Edits stay **uncommitted on the clone's `main`**. `main` is never committed to locally, so
every pull is a fast-forward. Dashboard → "Unpublished changes" lists them (`git status`
of `content/`, no network) with **Edit** and **Discard** (confirmation first; discarding
an added file deletes it, a modified or deleted one goes back to the last pulled version).

### What Publish does

1. **Pull.** Fetch `origin/main`. Files GitHub changed that you didn't are updated on disk
   (atomically); your edited files are kept. Then `main` and the index move to GitHub's
   commit (`git reset --mixed`).
2. **Commit** every change under `content/` on top of `main` (author `PUBLISH_AUTHOR_NAME`
   / `PUBLISH_AUTHOR_EMAIL`, default "GameHungry admin"), point the local branch
   `content/publish` at it, and put `main` back. The message is the pull request's title:
   `content: update <slug>, add <slug>` (or `content: publish N changes`).
3. **Push** that branch with `--force`: it only ever holds the latest publish. A second
   Publish with nothing new pushes nothing.
4. **Pull request.** Find the open one from `content/publish` to `main` and update its
   title and body, or open one; then enable **auto-merge (squash)** through GitHub's GraphQL
   API. Jenkins builds `PR-<n>`; when the required check is green GitHub merges it, deletes
   the branch, and the `main` build generates and deploys the site.

The list marks changes already in the pull request as **sent**. After the merge, the next
pull brings them back from GitHub and they stop being changes.

### Conflicts

A file changed both here and on GitHub since the last pull (an edit in your checkout,
pushed while the admin had unpublished edits of the same review) stops Publish **before
anything happens**: nothing pulled, committed or pushed (`409`). The page lists the files,
links to your version so you can copy text, and offers **Keep GitHub's version**, which
discards your edits of those files and pulls. Then edit again and Publish.

Not a conflict: GitHub having exactly your file, or exactly what you last sent (your
pull request was merged, and you edited the file again since).

Other failures (network, token, GitHub API) show the error (`502`); your changes stay
unpublished and Publish can be retried safely.

### Setup

1. Create a **fine-grained personal access token** on GitHub (Settings → Developer settings):
   repository access *only* `GameHungry`, permissions **Contents: Read and write** and
   **Pull requests: Read and write**, an expiry date.
2. `make publish-token`: hidden prompt; checks with the GitHub API that the token can push,
   writes it to `deploy/secrets/github-publish-token` (git-ignored, mode `0640`) and
   recreates the app.
3. Turn on **Settings → General → Pull Requests → Allow auto-merge** in the GitHub repo.
   Without it Publish still opens the pull request and says to merge it by hand.

The token is a compose secret, a file read at startup (`PUBLISH_TOKEN_FILE`): never an
environment variable, so `docker inspect` doesn't show it. The file is yours; the container
runs as the image's `nonroot` user and joins your group (`group_add`) to read it. Compose
can't copy secrets into a read-only container, and a changed secret file isn't a config
change for compose, hence `--force-recreate` in `make publish-token`. Without a token the
clone still works (public repo) and the dashboard says Publish is off.

| Variable | Set by compose to |
|---|---|
| `PUBLISH_REPO` | `RaulC-Pirvan/GameHungry`; unset: no clone, `-content` folder, Publish off |
| `PUBLISH_REPO_DIR` | `/srv/repo` (the `content-repo` volume) |
| `PUBLISH_TOKEN_FILE` | `/run/secrets/github_publish_token` |
| `PUBLISH_AUTHOR_NAME`, `PUBLISH_AUTHOR_EMAIL` | from `.env`, optional |

To start over with a fresh clone (this **loses unpublished edits**):
`docker compose -f deploy/docker-compose.yml rm -sf app && docker volume rm gamehungry_content-repo && make up`.
