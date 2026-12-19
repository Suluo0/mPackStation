#!/usr/bin/env bash
set -u
. "$(dirname "$0")/dev-local.sh"
for name in web server; do
  if pid="$(dev_owner "$name")"; then
    kill -TERM "$pid" || exit 1
    for i in $(seq 1 100); do
      dev_owner "$name" >/dev/null || break
      sleep 0.1
    done
    if dev_owner "$name" >/dev/null; then echo "[dev] $name still running" >&2; exit 1; fi
    rm -f -- "$LOGDIR/$name.pid" "$LOGDIR/$name.start"
  fi
done
echo "[dev] stopped local services"
