# Runbook: roll back the site

Use this when a deploy published something wrong: a broken page, a review published by mistake,
a missing stylesheet. There are two ways back: A uses the normal pipeline, B was tested on Floci.

| | A. Revert in Git (normal) | B. Restore S3 versions (emergency) |
|---|---|---|
| How | `git revert`, PR, merge; the pipeline deploys | copy the old file versions back in the bucket |
| Time | ~10 minutes (checks + build + deploy) | under a minute, no build |
| `main` afterwards | matches what is live | still has the bad commit: **do A as well** |
| Use when | almost always | the site is broken now and can't wait for CI |

## Find the bad deploy

- Jenkins → GameHungry → main: each build's **Publish** stage deployed one commit. Its
  `site.tar.gz` artifact is exactly what that build published (download it to compare).
- Deploy times, newest first (each deploy rewrites `index.html`):

      make deploys-local

## A. Revert in Git (normal)

1. Branch and revert the bad commit (squash merges: one commit per PR, so one revert undoes a PR):

       git switch main && git pull
       git switch -c fix/KAN-<nr>-revert-<short-description>
       git revert <bad commit sha>          # creates a new commit that undoes it

2. Push, open the PR, wait for the checks, merge. The main build deploys the reverted site,
   invalidates the CDN and runs the smoke test.
3. Check: the main build is green, the page is right in a browser.

The history keeps both the mistake and its undo, and `main` stays what is live.

## B. Restore S3 versions (emergency)

The site bucket keeps old versions of every file for 30 days, and the last 10 always
(`infra/modules/site`). The restore copies back, for every file, the version that was live at a
given moment, and deletes files that did not exist then. Copied versions keep their
Cache-Control and Content-Type. Nothing is lost: the bad versions stay in the history.

1. Pick the time of the **last good deploy** from `make deploys-local` (the line below the bad one).
2. Log in and look at the plan (dry run, changes nothing):

       source scripts/bao-login.sh
       make rollback-local T=2026-12-13T08:54:58+00:00

   It lists `restore <file> <version>` and `delete <file>` lines. Check that they match what the
   bad deploy changed.
3. Apply it. This also invalidates the CDN and runs the smoke test:

       make rollback-local T=2026-12-13T08:54:58+00:00 APPLY=1

   Expected: `done:` lines, `invalidation ... completed`, `smoke test passed`.
4. **Then do A.** Until the bad commit is reverted, the next deploy from `main` publishes it again.

Running the restore twice is safe: the second run finds nothing to do (files are compared by
content, not by version ID).

## Never

- Delete object versions or suspend versioning on the site bucket: that removes the way back.
- Fix the live site by hand in the bucket: the next deploy overwrites it, and Git no longer
  describes what is live.
- Replay an old main build in Jenkins as a rollback: it deploys old code while `main` still
  holds the bad commit, and the next push silently undoes it.

## On AWS (phase 13)

The same scripts work with the real bucket and distribution: `scripts/s3-restore.sh <bucket> <time>`
with deploy credentials (`scripts/with-deploy-creds.sh`), then `scripts/cdn-invalidate.sh` and
`scripts/smoke-test.sh https://<domain>`. The deploy role may list and read old versions, but not
delete them.
