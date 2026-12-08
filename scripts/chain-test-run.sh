#!/usr/bin/env bash
# Keep the historic entrypoint, with offline handler fixtures on the current router.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [ "$#" -ne 0 ]; then
  printf '%s\n' 'Usage: scripts/chain-test-run.sh. Redirect stdout to retain a log.' >&2
  exit 2
fi

exec bash "$ROOT/scripts/verify-contract.sh"
