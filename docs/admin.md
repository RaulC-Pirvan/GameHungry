# Admin UI

`blog serve` (the `app` service, http://localhost:8080) serves the preview on `/` and the
admin on `/admin/`. The admin is never part of the generated site.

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
  The next Publish (11.10) commits the file.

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
next **Publish** (task 11.10) commits the deletion, so committed versions stay recoverable
from Git. Before that, `git restore content/reviews/<slug>.md` brings the file back. A
review that was never committed is gone for good.

For this the `app` service mounts `content/` read-write and runs with your UID
(`user: "${UID:-1000}:${GID:-1000}"`), so files it changes stay yours.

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
