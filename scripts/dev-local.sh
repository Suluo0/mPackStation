# Shared by dev.sh and dev-stop.sh. Base all paths on this checkout.
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)" || exit 1
export MPACK_DEV_ROOT="$ROOT/.tmp/dev-local"
export MPACK_AI_DEBUG_DIR="$MPACK_DEV_ROOT/ai-debug"
DATA="$MPACK_DEV_ROOT/data"
LOGDIR="$MPACK_DEV_ROOT/logs"
for dir in "$ROOT/.tmp" "$MPACK_DEV_ROOT" "$DATA" "$LOGDIR" "$MPACK_DEV_ROOT/config" "$MPACK_DEV_ROOT/projects" "$MPACK_AI_DEBUG_DIR" \
  "$DATA"/{blobs,cache,logs,run-sessions,tmp,vcs-export}; do
  if [ -L "$dir" ] || { [ -e "$dir" ] && [ ! -d "$dir" ]; }; then
    echo "[dev] refusing unsafe directory $dir" >&2
    exit 1
  fi
done
for file in "$MPACK_DEV_ROOT/server" "$DATA/mpackstation.db" "$DATA/mpackstation.db"-{shm,wal,journal} "$DATA/server.lock" \
  "$MPACK_DEV_ROOT/config"/{config.toml,appsettings.json,secrets.json,secretbox.key} "$LOGDIR"/{server,web}.{log,pid,start}; do
  # POSIX find -links works with both BSD and GNU tools. Reject symlinks,
  # including dangling ones, before inspecting regular files.
  if [ -L "$file" ] || { [ -e "$file" ] && { [ ! -f "$file" ] || [ -z "$(find "$file" -prune -links 1 -print)" ]; }; }; then
    echo "[dev] refusing unsafe file $file" >&2
    exit 1
  fi
done

dev_owner() {
  local name="$1" pid stamp
  [ -f "$LOGDIR/$name.pid" ] && [ -f "$LOGDIR/$name.start" ] || return 1
  read -r pid < "$LOGDIR/$name.pid" || return 1
  case "$pid" in ''|*[!0-9]*|0|1) return 1 ;; esac
  stamp="$(ps -p "$pid" -o lstart=)" || return 1
  [ -n "$stamp" ] && [ "$ROOT $stamp" = "$(cat "$LOGDIR/$name.start")" ] || return 1
  printf '%s\n' "$pid"
}

dev_record() {
  local stamp
  stamp="$(ps -p "$2" -o lstart=)" || return 1
  printf '%s %s\n' "$ROOT" "$stamp" > "$LOGDIR/$1.start" &&
    printf '%s\n' "$2" > "$LOGDIR/$1.pid"
}
