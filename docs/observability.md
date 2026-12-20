# Observability

Phase 12: metrics (Prometheus), logs (Loki), dashboards and alerts (Grafana), all local.
This page grows with each task.

```
make grafana-password  # once: Grafana's admin password (hidden prompt)
make alert-webhook     # once: Discord webhook for alerts, from OpenBao (needs BAO_TOKEN)
make monitoring    # Prometheus :9090, Pushgateway :9091, cAdvisor :8089, Loki :3100, Alloy :12345, Grafana :3000
make prom-check    # validate deploy/prometheus/prometheus.yml (also a CI stage)
make log-check     # validate the Loki and Alloy configs (also a CI stage)
make grafana-export uid=<uid> out=deploy/grafana/dashboards/<Folder>/<name>.json  # UI -> repo
make alert-test    # a test notification through the Discord contact point
make prom-reload   # re-read the config without a restart
```

## App metrics: `/metrics` (12.1)

`blog serve` exposes Prometheus metrics on a **separate listener**, `-metrics-addr`
(default `127.0.0.1:2112`; the container uses `:2112`, published as `127.0.0.1:2112`):

```
make metrics                       # gamehungry_* lines
curl -s localhost:2112/metrics     # everything, Go runtime included
```

It is not on `:8080`: Prometheus scrapes with a Host like `app:2112`, which the host check of
the main port (11.11) would reject, and the metrics never share a port with the admin.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `gamehungry_http_requests_total` | counter | `route`, `method`, `code` | requests answered |
| `gamehungry_http_request_duration_seconds` | histogram | `route`, `method` | time to answer (buckets 5 ms to 10 s) |
| `gamehungry_http_requests_in_flight` | gauge | | requests being answered now |
| `gamehungry_log_messages_total` | counter | `level` (`warn`, `error`) | log records at warning and above |
| `go_*`, `process_*`, `go_build_info` | | | Go runtime (GC, goroutines, memory) and process (CPU, RSS, open files) |

**`route` is the ServeMux pattern that matched** (`/reviews/{slug}/{$}`,
`/admin/reviews/{slug}/edit`), never the raw path: one series per route, so a scanner trying
random URLs can't create millions of series (each series costs Prometheus memory). Requests
answered before any routing, like the host check's 421, are `route="unmatched"`. Methods
other than the standard ones become `OTHER`, for the same reason.

**Errors** are the `code` label, plus the log counter for errors that never become an HTTP
status (a failed `git pull` at startup, for example):

```promql
# requests per second, by route
sum by (route) (rate(gamehungry_http_requests_total[5m]))
# share of requests failing with 5xx
sum(rate(gamehungry_http_requests_total{code=~"5.."}[5m])) / sum(rate(gamehungry_http_requests_total[5m]))
# 95th percentile latency, by route
histogram_quantile(0.95, sum by (le, route) (rate(gamehungry_http_request_duration_seconds_bucket[5m])))
# errors logged in the last hour
increase(gamehungry_log_messages_total{level="error"}[1h])
```

`/healthz` (the Docker healthcheck, every 10 s) is counted like any route; filter it out with
`route!="/healthz"` where it gets in the way.

## Generation metrics: Pushgateway (12.1)

`blog generate` runs for a second in a Jenkins build and exits: nothing would still be there to
scrape. So it **pushes** its result to a Prometheus Pushgateway, which keeps the last push for
Prometheus to scrape (the standard pattern for batch jobs):

```
blog generate -pushgateway http://pushgateway:9091   # or PUSHGATEWAY_URL; empty: no push
```

| Metric (job `gamehungry_generate`) | Meaning |
|---|---|
| `gamehungry_generate_duration_seconds` | how long the last run took (pages + feeds) |
| `gamehungry_generate_success` | 1 if the last run succeeded, 0 if it failed |
| `gamehungry_generate_last_success_timestamp_seconds` | Unix time of the last successful run |
| `gamehungry_generate_pages`, `_reviews`, `_drafts_skipped` | counts from the last successful run |

All gauges: the Pushgateway keeps only the last value, so each means "the last run". The push
is a `POST`, which replaces only the metrics sent: a failed run sends duration and
`success 0` and leaves the last success timestamp and counts as they were, which is what an
alert like "no successful generation for a day" needs. A failed push is a warning in the log;
it never fails the generation or the deploy.

In Jenkins the Generate stage runs it with `-pushgateway http://pushgateway:9091` and
`--network host` (the dind container's network, which resolves compose service names), so
every main build updates these values.

## Prometheus (12.2)

The `prometheus` service (profile `monitoring`) reads its configuration from
[deploy/prometheus/prometheus.yml](../deploy/prometheus/prometheus.yml) (its directory is mounted
read-only: a single-file bind mount pins the file's inode, so after a `git checkout` replaced
the file even `make prom-reload` kept reading the old one),
scrapes every 15 s and keeps 15 days or 2 GB in the `prometheus-data` volume, whichever
limit comes first. Targets: http://localhost:9090/targets.

| Job | Target | What it gives |
|---|---|---|
| `prometheus` | `localhost:9090` | Prometheus itself: series count, scrape durations, TSDB size |
| `app` | `app:2112` | the app's metrics above |
| `pushgateway` | `pushgateway:9091` | `gamehungry_generate_*` from Jenkins builds; `honor_labels` keeps their `job` label |
| `jenkins` | `jenkins:8080/prometheus/` | builds (result, duration per job), queue, executors, JVM; from the `prometheus` plugin |
| `openbao` | `openbao:8200/v1/sys/metrics?format=prometheus` | requests, tokens, leases, audit health, and `vault_core_unsealed` |
| `cadvisor` | `cadvisor:8080` | CPU, memory and network of every container (12.3) |
| `loki` | `loki:3100` | lines and bytes received, query latency (12.4) |
| `alloy` | `alloy:12345` | lines read per container, push errors and retries (12.4) |
| `grafana` | `grafana:3000` | Grafana's own HTTP, DB and datasource request metrics (12.4) |

**Networks.** Prometheus is on `default` (Jenkins, OpenBao, Pushgateway) and on `admin`,
the only way to the app since 11.11. `deploy/compose_test.go` allows exactly Floci and
Prometheus next to the app there: Prometheus is our infrastructure, not pull request code.
CI build containers still can't reach the app; they can reach the Pushgateway, which is
how Generate pushes.

**No credentials on the scrapes**, on purpose, each with its reason:

- Jenkins' `/prometheus/` endpoint is unauthenticated (the plugin's default). It shows job
  names and build results, which are on GitHub anyway; Jenkins is only on `127.0.0.1` and
  the compose network.
- OpenBao's listener has `telemetry { unauthenticated_metrics_access = true }`. Metrics are
  counts and timings, never secret values. A token for Prometheus would need its own policy
  and renewal. OpenBao answers even when sealed, with `vault_core_unsealed 0`, which is
  better than a dead target: an alert can say exactly what to do (12.7).

A change to `deploy/openbao/config.hcl` needs an OpenBao restart, which seals it:
`docker restart gamehungry-openbao-1 && make unseal`.

**Pushgateway.** It keeps pushed metrics in `/pushgateway/metrics.db` (volume
`pushgateway-data`, written every minute), so a restart doesn't forget when the site was
last generated successfully.

**Hardening, like the other services.** Both images are pinned by digest and run as `nobody`,
with a read-only root filesystem, all capabilities dropped and `no-new-privileges`. Their
UIs are only on `127.0.0.1`. The Prometheus UI and API have no login: anyone on this machine
can query them, which is fine for a local stack.

## Container metrics: cAdvisor (12.3)

`cadvisor` (profile `monitoring`, UI on http://localhost:8089) reads every container's
cgroup counters and exports them per container, labelled with the container
name (`name="gamehungry-app-1"`) and its compose service
(`container_label_com_docker_compose_service="app"`).

```promql
# CPU cores used, by service
sum by (container_label_com_docker_compose_service) (rate(container_cpu_usage_seconds_total{name!=""}[5m]))
# memory in use (working set: what the kernel can't simply drop), by container
container_memory_working_set_bytes{name!=""}
# network received, bytes per second, by container
rate(container_network_receive_bytes_total{name!=""}[5m])
```

Only `cpu`, `memory` and `network` are enabled (`--enable_metrics`), and only
the compose service label is copied from Docker's labels: the defaults would export disk,
process, TCP and per-CPU series plus every Docker label for every container, ten times more
series for nothing we graph. OOM events are left out: cAdvisor reads them from `/dev/kmsg`,
which an unprivileged container doesn't get, so the counter would always say 0.

**What it can see, and how.** cAdvisor runs unprivileged (read-only, all capabilities
dropped), with three openings, each for one kind of data:

| Setting | Why |
|---|---|
| `cgroup: host` | In its own cgroup namespace it sees only its own cgroup (`0::/`). With the host's, the read-only `/sys/fs/cgroup` Docker gives it shows `docker/<id>` for every container. |
| `pid: host` | Network counters are per network namespace: cAdvisor reads `/proc/<pid>/net/dev` of a process in each container, so it must see those processes. |
| volume `docker-layerdb` (read-only) | The docker factory maps each container to its overlay2 layer via `/var/lib/docker/image/overlay2/layerdb/mounts/<id>/mount-id` and skips containers it can't map. |

The usual cAdvisor recipe bind-mounts `/`, `/sys` and `/var/lib/docker` from the host. On
Docker Desktop with WSL integration a bind mount resolves in the WSL distro, not in the
engine's VM: those are the wrong directories (and Docker creates any missing one, empty, in
the distro). `docker-layerdb` is instead a `local` volume with `o: bind`: the engine itself
does the mount, so the path is the engine's own, on Docker Desktop and on plain Linux alike.
And only the layer map is mounted, not the containers' files.

**The Docker socket goes through a proxy.** cAdvisor asks Docker which cgroup is which
container. The socket is root on the Docker host even mounted `:ro` (that protects the file,
not the API behind it). So `docker-proxy` (tecnativa/docker-socket-proxy, HAProxy) is the
only service that mounts it. It allows `GET` on `/containers`, `/info` and `/version`, and
every other call gets `403`, all writes included. It sits on the `internal` network `docker-api`, shared only
with cAdvisor. `deploy/compose_test.go` fails if another service mounts the socket or joins
that network.

**Docker's image store must be the classic one (overlay2).** Docker 29 defaults to the
containerd image store. With it, cAdvisor also needs containerd's socket to recognise
Docker containers (`container/docker/factory.go`: only when the storage driver is
`overlayfs`). Docker Desktop keeps containerd's socket inside its VM, not reachable without running
cAdvisor privileged (root on the Docker VM). Without it cAdvisor still exports cgroup IDs, but no names. So Docker Desktop runs with
*Settings → General → Use containerd for pulling and storing images* **off**. Check with
`docker info -f '{{.Driver}}'`; it should print `overlay2`. Switching hides images from the other
store (rebuilt or pulled again on the next `make`); volumes are not affected.

## Logs: Loki and Grafana Alloy (12.4)

Every container's stdout and stderr ends up in Loki, searchable from Grafana
(http://localhost:3000 → Explore → Loki). Kept 14 days.

```
container stdout/stderr ── Docker API ──> docker-proxy ──> Alloy ──push──> Loki <──query── Grafana
```

- **Alloy** ([deploy/alloy/config.alloy](../deploy/alloy/config.alloy)) discovers containers
  every 15 s and follows their logs through the Docker API, behind the same read-only
  `docker-proxy` as cAdvisor (`GET /containers/<id>/logs`; `NETWORKS: 1` was added for the
  discovery's network labels). Not log files: on Docker Desktop those are in the engine VM,
  and a bind mount would point into the WSL distro (see cAdvisor above). It remembers how far
  it read in the `alloy-data` volume, so a restart doesn't send lines twice. Its UI on
  http://localhost:12345 shows the pipeline and each component's health.
- **Loki** ([deploy/loki/loki.yaml](../deploy/loki/loki.yaml)) runs as one process with
  everything on the `loki-data` volume (TSDB index, filesystem chunks); the compactor deletes
  chunks older than `retention_period`. No auth: single tenant, only on the compose network
  and `127.0.0.1:3100`.
- **Grafana** gets the Loki datasource from its provisioning files, read-only in the UI
  (see "Grafana as code" below).

**Labels.** Loki indexes labels, not text, so they stay few and low-cardinality:

| Label | Example | From |
|---|---|---|
| `service` | `app`, `jenkins`, `openbao` | compose service |
| `container` | `gamehungry-app-1` | container name |
| `stream` | `stdout`, `stderr` | Docker |
| `source` | `docker` | fixed: how the line was collected |

Everything else is filtered at query time. The app logs JSON (slog), so `| json` turns its
fields into filterable values:

```logql
# every line of one service
{service="jenkins"}
# app requests that failed
{service="app"} | json | status >= 500
# warnings and errors from the app
{service="app"} | json | level=~"WARN|ERROR"
# lines containing a word, across all services
{source="docker"} |= "sealed"
# error lines per service, per minute (a metric from logs)
sum by (service) (count_over_time({source="docker"} |~ "(?i)error" [1m]))
```

**What is not collected.** CI build containers run inside `docker` (dind), not on Docker
Desktop's engine, so the proxy doesn't see them; their output is in the Jenkins build log.
The static site on S3/CloudFront has no container (its logs are 12.8's CloudWatch).

**Grafana's admin.** `make grafana-password` asks for the password twice (hidden) and writes
`deploy/secrets/grafana-admin-password` (git-ignored, mode 0640). Grafana reads it through
`GF_SECURITY_ADMIN_PASSWORD__FILE` only when it creates its database (first start); later
runs of `make grafana-password` also reset it in the running Grafana through `grafana cli`,
with the password on stdin. `make monitoring` refuses to start without the file. Sign-up and
anonymous access are off, so every API call needs a login.

**Hardening.** All three images are pinned by digest and run as non-root users (Loki 10001,
Alloy 473 instead of its default root, Grafana 472 with your group for the password file),
read-only root filesystems, all capabilities dropped, `no-new-privileges`, UIs on
`127.0.0.1` only. Grafana has `GF_PLUGINS_PREINSTALL_DISABLED`: otherwise it downloads
unpinned plugins (CloudWatch, traces, drilldown apps...) from grafana.com on every start;
the Loki datasource is built in. Usage reporting and update checks are off in all three.
Loki's image is distroless (no shell, no `wget`), so it has no compose healthcheck:
Prometheus' `up{job="loki"}` covers it. Alloy's image has no HTTP client either; its
healthcheck sends `GET /-/ready` with bash's `/dev/tcp`.

## Grafana as code (12.5)

Nothing in Grafana is configured by hand: datasources and dashboards are files in the repo,
loaded at start and kept in step while it runs. A fresh `grafana-data` volume gives the same
Grafana; the volume only holds users, preferences and what the UI saves on its own.

```
deploy/grafana/                     -> /etc/grafana/repo (read-only, one mount)
  provisioning/                     GF_PATHS_PROVISIONING points here
    datasources/datasources.yaml    Prometheus (uid prometheus, default) and Loki (uid loki)
    dashboards/dashboards.yaml      the provider: where dashboard files are, and the rules
    alerting/rules.yaml             alert rules (12.7)
    alerting/contact-points.yaml    Discord contact point, message template, notification policy
    plugins/plugins.yaml            empty: no app plugins
  dashboards/
    GameHungry/*.json               one Grafana folder per directory
```

`deploy/grafana` is mounted once, as a whole. A bind mount pins the directory it was
created with: when git deletes a directory (checking out a branch that doesn't have it) and
recreates it, the container keeps showing the deleted one, empty. That happened with a
separate mount for `dashboards/`. After checking out a branch older than `deploy/grafana`
itself, recreate Grafana: `docker compose -f deploy/docker-compose.yml --profile monitoring
up -d --force-recreate grafana`. The empty `plugins.yaml` exists because Grafana logs an error
at every start for a missing provisioning directory.

**Datasources.** Each has a fixed `uid`, which is what dashboards refer to, so a uid never
changes once used. `editable: false` makes them read-only in the UI (deleting one through
the API gives `403`). `prune: true` makes the file the whole truth: a datasource removed
from it is deleted from Grafana at the next start.

**Dashboards.** The provider rescans the directory every 30 s, so editing a JSON file shows
up without a restart. `allowUiUpdates: false`: the UI can't save over a provisioned
dashboard (`400 Cannot save provisioned dashboard`), nor delete it (`disableDeletion`), so
the file and what Grafana shows can't drift apart. Changing a dashboard therefore goes:

1. edit the JSON in the repo, or in the UI: change it, then *Save as* a copy;
2. for a UI copy, `make grafana-export uid=<copy's uid> out=deploy/grafana/dashboards/GameHungry/<name>.json`
   (drops `id` and `version`, which belong to that Grafana's database), then set the uid
   and title back to the original's and delete the copy in the UI;
3. `go test ./deploy/`, commit, PR. The file is loaded within 30 s.

**Checked in CI.** `deploy/grafana_test.go` (part of `go test ./...`) fails if a datasource
has no uid, a duplicate uid or is editable, or if a dashboard isn't valid JSON, has no uid
(Grafana would generate a new one each start, breaking links) or a uid over 40 characters,
reuses a uid or a title in its folder, keeps an exported `id`, or refers to a datasource uid
that isn't provisioned.

**The Logs dashboard** (folder GameHungry, uid `gamehungry-logs`): pick services and an
optional case-insensitive regex; it shows log lines per service, lines that mention
warn/error/fatal/panic per service, and the lines themselves.

## Dashboards (12.6)

Four dashboards in the GameHungry folder, linked to each other at the top (every one is
tagged `gamehungry`). Time range and refresh default to the last 6 hours, every 30 s.

**App** (`gamehungry-app`, Prometheus job `app`, Pushgateway, Loki):

- requests/s, share of 5xx, p95 latency, requests in flight, errors logged, uptime;
- requests/s by route and by status code; p50/p95/p99 latency and p95 by route;
- warnings and errors logged, memory (RSS and Go heap), goroutines;
- site generation: result of the last `blog generate`, time since the last success,
  duration, pages, reviews, drafts skipped;
- the app's WARN and ERROR log lines from Loki.

`/healthz` is left out of traffic and latency: the compose healthcheck calls it every few
seconds and would drown real visits. Counters only exist once a route was hit after the
app started, so the requests/s stat adds `or vector(0)` to say 0 instead of "No data".

**Containers** (`gamehungry-containers`, cAdvisor), filter by compose service:

- running containers, CPU (cores), memory, share of the host's memory, network in/out;
- CPU, memory, network received and sent, per service;
- a table with one row per container: CPU, memory, traffic, and time since it (re)started.

**Jenkins** (`gamehungry-jenkins`, the Jenkins prometheus plugin), filter by job:

- **success rate** and number of builds, the result and duration of the last `main` build,
  queue length and busy executors;
- **build duration** of each job's last build over time, and the success rate over time;
- how long each stage of the last `main` build took; a table of jobs with last result,
  duration, start, builds and successful builds;
- queue and executors over time.

The plugin's build counters (`default_jenkins_builds_total_build_count_total`, `..._success_...`)
start at 0 when Jenkins starts, so the success rate is "since Jenkins last started". A
time-window rate with `increase()` would be wrong here: a PR job's counter appears already
at 1, and `increase()` doesn't count that first build, so most PR builds would be missed.
PR jobs disappear from the metrics once their branch is merged and deleted.

**Logs** (`gamehungry-logs`, 12.5): see above.

Every query of every panel was run through Grafana's `/api/ds/query` against the live stack
before committing; `deploy/grafana_test.go` keeps their datasource references valid.

## Alerts (12.7)

Grafana evaluates the rules in
[deploy/grafana/provisioning/alerting/rules.yaml](../deploy/grafana/provisioning/alerting/rules.yaml)
every minute against Prometheus and posts to Discord, in the channel Jenkins already uses
for main builds (task 10.7). Rules, contact point, message template and policy are all
provisioned (Alerting → Alert rules in Grafana shows them, read-only).

| Rule | Severity | Fires when | Pending |
|---|---|---|---|
| Target down | critical | a Prometheus target doesn't answer (`up == 0`): app, Jenkins, OpenBao, Loki... | 2m |
| Container gone | critical | a compose service ran in the last hour and has no running container now | 1m |
| Container restarting | warning | the same container started at least twice in 15 minutes (a crash loop under `restart: unless-stopped`) | 0 |
| Container unhealthy | warning | its compose healthcheck has failed for 3 minutes (cAdvisor `container_health_state == 0`) | 3m |
| Main build failed | critical | the last build of `main` is FAILURE or UNSTABLE: the site wasn't published | 0 |
| Build failed | warning | the same for another branch or PR (jobs of deleted branches are ignored) | 0 |
| OpenBao sealed | critical | `vault_core_unsealed == 0`: Jenkins can't read its secrets; run `make unseal` | 1m |

**How a rule is written.** Query A returns one series per watched thing, with 1 for bad and
0 for fine (`up == bool 0`), or a value only when something is wrong (Container gone);
expression C (a threshold) fires on `> 0`. Each series is its own alert instance, so
"pushgateway down" and "jenkins down" fire and resolve separately. `noDataState: OK`: no
data isn't a problem in itself, because a dead source is what Target down is for (no
Jenkins metrics means Jenkins is down, already alerted once, not five times).

**Notifications.** One policy sends everything to the `discord` contact point, grouped by
rule: three containers gone make one message. It waits 30 s for more of the same rule,
updates a group at most every 5 minutes, repeats what is still firing every 12 hours, and
says when an alert resolves. The template (`gamehungry.title`, `gamehungry.message`) gives a
title like "🔴 1 firing: Target down" and one line per alert with its summary and what to do.

**Timings, measured.** Stopping the Pushgateway: Target down arrived after ~5 min (2 min of
pending, evaluation every minute, 30 s group wait); Container gone also after ~5 min,
because cAdvisor keeps reporting a stopped container for a few minutes. Both resolved
messages came ~4 min after starting it again.

**Limits.**
- Container gone resolves by itself an hour after the container stopped, even if it stays
  stopped: the query only looks back one hour. Target down keeps firing for services that
  Prometheus scrapes.
- Grafana itself, Prometheus and cAdvisor are the alerting path: if they are down, nothing
  alerts. Stopping the whole stack (`make down`) is silent, on purpose.
- The build counters reset when Jenkins restarts, but the last result per job doesn't: a red
  main stays red until a build passes.

**The webhook.** The contact point reads its URL with `$__file{/run/secrets/discord_webhook}`,
a compose secret written by `make alert-webhook` from OpenBao's `secret/jenkins/discord`
(the URL is never printed or put in Git). Grafana refuses to start with an empty one, so
`make monitoring` checks the file first. Changing it needs a new container (`make
alert-webhook` does `--force-recreate`): a secret is a single-file bind mount.

`make alert-test` sends a test notification through the contact point with Grafana's stored
webhook and our template. `deploy/grafana_test.go` checks that every rule has a unique uid,
queries provisioned datasources, has a condition naming one of its queries, a severity and
a summary, and that the policy sends to an existing contact point.
