#!/usr/bin/env bash
# Verify Go launcher integration contracts and the Rust core without a product service.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [ "$#" -ne 0 ]; then
  printf '%s\n' 'This command runs offline fixtures. Use the standard workbench for authorized game launch testing.' >&2
  exit 2
fi

(cd "$ROOT/apps/server" && go test ./internal/httpapi ./internal/service/launcher)
(cd "$ROOT/launcherCore" && cargo test --locked)
