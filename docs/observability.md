# Observability

Phase 12: metrics (Prometheus), logs (Loki), dashboards and alerts (Grafana), all local.
This page grows with each task.

```
make monitoring    # Prometheus http://localhost:9090 and the Pushgateway http://localhost:9091
make prom-check    # validate deploy/prometheus/prometheus.yml (also a CI stage)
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
[deploy/prometheus/prometheus.yml](../deploy/prometheus/prometheus.yml), mounted read-only,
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
