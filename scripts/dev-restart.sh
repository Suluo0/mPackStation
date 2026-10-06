#!/usr/bin/env bash
# 本地开发：重建后端二进制并以前台方式重启（供 agent 在后台任务里拉起）。
#
# 用法（在项目根目录）：
#   bash scripts/dev-restart.sh            # 重建 + 前台启动（阻塞）
#
# 为什么要显式给 MPACK_LAUNCHER_BIN：后端用 workbenchRoot() = filepath.Dir(dataDir)
# 推导内核路径，dataDir 在 %TEMP% 时会推到完全无关的地方，内核就找不到。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="$ROOT/.tools/go/bin/go"
BIN="$ROOT/.tools/bin/mpack-server.exe"
DATA="${MPACK_DATA_DIR:-C:/Users/suluo/AppData/Local/Temp/mpack-data}"
ADDR="${MPACK_ADDR:-127.0.0.1:18872}"

cd "$ROOT/apps/server"
"$GO" build -o "$BIN" ./cmd/server

rm -f "$DATA/server.lock"
export MPACK_LAUNCHER_BIN="$ROOT/.tools/launcher/mpack-launcher.exe"
export MPACK_LOG_LEVEL="${MPACK_LOG_LEVEL:-debug}"
exec "$BIN" -data "$DATA" -addr "$ADDR"
