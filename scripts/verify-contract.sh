#!/usr/bin/env bash
# Verify production handlers with in-process fixtures and frontend contracts.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
case "${1:-}" in
  ''|--skip-proxy) ;;
  *) printf '%s\n' 'Usage: scripts/verify-contract.sh [--skip-proxy]' >&2; exit 2 ;;
esac

(cd "$ROOT/apps/server" && go test ./internal/httpapi ./internal/config ./internal/store ./internal/task)
(cd "$ROOT/apps/web3" && npm run test && node --test tests/*.test.mjs)
