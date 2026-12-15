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
Ctrl+B / Ctrl+I / Ctrl+K) and a word count. Submitting checks the review with the same
rules as the generator and lists every problem at once. The slug of an existing review
comes from the URL and can't be changed in the form.

### Live preview

Next to the form, the review is rendered by the server with the **public** review template
(the same `site.Site` the preview and the generator use), half a second after you stop
typing. `web/admin/preview.js` posts the form to `POST /admin/reviews/preview` into an
iframe and keeps your scroll position. Half-written forms preview too; problems are listed
by "Check". Without JavaScript the "Preview" button opens the same page in a new tab.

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
