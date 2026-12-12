#!/usr/bin/env bash
# One-screen health check of the local stack (task 9.8), with the next step for anything not OK.
# Used by the restart runbook (docs/runbooks/restart.md). Needs no token; exits 1 if action is needed.
set -uo pipefail

PROJECT=${COMPOSE_PROJECT:-gamehungry}
todo=0

ok() { printf '  \033[32mOK\033[0m    %-9s %s\n' "$1" "$2"; }
warn() { printf '  \033[33mWAIT\033[0m  %-9s %s\n' "$1" "$2"; }
bad() { printf '  \033[31mTODO\033[0m  %-9s %s\n' "$1" "$2"; todo=1; }
off() { printf '  \033[2m--    %-9s %s\033[0m\n' "$1" "$2"; }

# state <service>: "missing", or "<status> <health> <restart count>" of its container.
state() {
  local out
  if out=$(docker inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}} {{.RestartCount}}' \
    "$PROJECT-$1-1" 2>/dev/null); then echo "$out"; else echo missing; fi
}

if ! docker info >/dev/null 2>&1; then
  bad docker "not reachable: start Docker Desktop (WSL integration on), then run make status again"
  exit 1
fi
ok docker "daemon reachable"

# OpenBao first: Jenkins depends on it.
bao_ok=0
read -r st _ _ <<<"$(state openbao)"
if [ "$st" != running ]; then
  bad openbao "not running ($st): make openbao, then make unseal"
else
  docker exec "$PROJECT-openbao-1" bao status >/dev/null 2>&1
  case $? in
    0) ok openbao "running, unsealed"; bao_ok=1 ;;
    2) bad openbao "running but SEALED: make unseal (2 of the 3 unseal keys)" ;;
    *) bad openbao "running but not answering: make logs s=openbao" ;;
  esac
fi

read -r st health restarts <<<"$(state jenkins)"
if [ "$st" = missing ]; then
  off jenkins "not started (make jenkins)"
elif [ "$st/$health" = running/healthy ]; then
  ok jenkins "http://localhost:8090"
elif [ "$bao_ok" != 1 ]; then
  # Strict JCasC: without OpenBao, Jenkins exits at boot and Docker restarts it (restart loop).
  bad jenkins "not up ($st, $restarts restarts): waits for OpenBao; after make unseal it retries within 1 minute"
elif [ "$health" = starting ]; then
  warn jenkins "booting (about 1 minute)"
else
  bad jenkins "$st/$health ($restarts restarts): make logs s=jenkins"
fi

# The rest only report; none of them needs OpenBao.
for svc in smee registry docker floci app; do
  label=$svc; [ "$svc" = docker ] && label=dind   # the Docker-in-Docker service of CI builds
  read -r st health _ <<<"$(state "$svc")"
  case "$st/$health" in
    missing/*) off "$label" "not started" ;;
    running/healthy | running/none) ok "$label" "running" ;;
    running/starting) warn "$label" "starting" ;;
    *) bad "$label" "$st/$health: make logs s=$svc" ;;
  esac
done

exit $todo
