#!/usr/bin/env bash
# Use the platform's maintained dev entry points for process ownership and recovery.
case "${OS:-}" in
  Windows_NT) printf '%s\n' 'Use scripts/dev-stop.ps1 followed by scripts/dev.ps1.' >&2 ;;
  *) printf '%s\n' 'Use scripts/dev-stop.sh followed by scripts/dev.sh.' >&2 ;;
esac
exit 2
