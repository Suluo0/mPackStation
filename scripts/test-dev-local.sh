#!/usr/bin/env bash
# Exercise dev-local.sh with a scratch checkout. No processes or ports needed.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd -P)"
[ ! -L "$root/.tmp" ] || exit 1
mkdir -p "$root/.tmp"
fixture="$(mktemp -d "$root/.tmp/dev-test-XXXXXXXX")"
data="$fixture/.tmp/dev-local/data"
cleanup() {
  rm -f -- "$data/mpackstation.db-wal" "$fixture/source" "$fixture/scripts/dev-local.sh"
  rmdir "$data" "$fixture/.tmp/dev-local" "$fixture/.tmp" "$fixture/scripts" "$fixture"
}
trap cleanup EXIT
mkdir -p "$fixture/scripts" "$data"
cp "$root/scripts/dev-local.sh" "$fixture/scripts/"
export MPACK_DEV_DATA="$fixture/unexpected-override"
(
  . "$fixture/scripts/dev-local.sh"
  [ "$DATA" = "$data" ]
  [ "$MPACK_DEV_ROOT" = "$fixture/.tmp/dev-local" ]
)
printf '%s\n' untouched > "$fixture/source"
ln "$fixture/source" "$data/mpackstation.db-wal"
if ( . "$fixture/scripts/dev-local.sh" ) 2>/dev/null; then
  echo 'Hard-linked SQLite sidecar accepted.' >&2
  exit 1
fi
[ "$(cat "$fixture/source")" = 'untouched' ]
echo 'Worktree paths and link preflight verified.'
