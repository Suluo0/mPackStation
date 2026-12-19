#!/usr/bin/env bash
# mPackStation dev：一键启动唯一标准服务（后端 18872 + 前端 5271，AGENTS.md 定稿）。
# macOS / Linux；Windows 用 scripts/dev.ps1（同端口、同数据目录口径，2026-10-05 对齐）。
set -u

. "$(dirname "$0")/dev-local.sh"
if [ -d "$DATA" ] && [ ! -f "$DATA/mpackstation.db" ] && [ -n "$(find "$DATA" -mindepth 1 -maxdepth 1 -print -quit)" ]; then
  echo "[dev] mpackstation.db is missing from a nonempty data directory. Existing files were preserved." >&2
  exit 1
fi
for name in server web; do
  if owner_pid="$(dev_owner "$name")"; then
    echo "[dev] 当前工作树的 $name 正在启动或运行（PID $owner_pid）。查看 $LOGDIR 中的日志。"
    exit 0
  fi
done
mkdir -p "$LOGDIR" || exit 1
command -v lsof >/dev/null || { echo '[dev] lsof is required to check local ports.' >&2; exit 1; }

port_busy() { lsof -t -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }

if port_busy 18872; then echo "[dev] 18872 已占用，先 scripts/dev-stop.sh"; exit 1; fi
if port_busy 5271;  then echo "[dev] 5271 已占用，先 scripts/dev-stop.sh"; exit 1; fi

# ── 代理透传（带存活检测） ──────────────────────────────────────────────
# 后端要访问 Modrinth / CurseForge 才能搜索、解析依赖。曾经后端进程环境里
# 没有任何 proxy 变量（脚本没透传），结果两个平台全不可达 → 搜索一律返回
# total=0、降级区也没了，看着像「代码改坏了」，实际是出不了网。
# 这里显式透传系统代理，并保证回环地址不走代理。
#
# 反过来也一样坑（2026-10-04 排查确认）：shell 里挂着一个已经死掉的代理
# （端口没人监听），Go 的 HTTP transport 默认遵循代理 env，于是所有平台请求
# 经由死代理全部失败 —— 症状与「完全断网」一模一样。所以透传前先探测代理
# 是否真的活着，死代理一律剥离并提示。
sys_proxy="${HTTPS_PROXY:-${https_proxy:-${HTTP_PROXY:-${http_proxy:-}}}}"
if [ -n "$sys_proxy" ]; then
  if curl -s -m 3 -o /dev/null -x "$sys_proxy" https://api.modrinth.com 2>/dev/null; then
    export HTTP_PROXY="${HTTP_PROXY:-${http_proxy:-$sys_proxy}}"
    export HTTPS_PROXY="${HTTPS_PROXY:-${https_proxy:-$sys_proxy}}"
    export http_proxy="${http_proxy:-$HTTP_PROXY}"
    export https_proxy="${https_proxy:-$HTTPS_PROXY}"
    export NO_PROXY="${NO_PROXY:-127.0.0.1,localhost}"
    export no_proxy="${no_proxy:-$NO_PROXY}"
    echo "[dev] 已启用代理。"
  else
    unset HTTP_PROXY HTTPS_PROXY http_proxy https_proxy ALL_PROXY all_proxy
    echo "[dev] WARNING: 代理没有响应，已移除代理环境变量再启动后端。" \
         "（直连平台；如果你确实需要走代理，请先把代理拉起来）"
  fi
fi

# The parent of the development database now lives below .tmp. Point the
# backend at this checkout's launcher explicitly, just like dev.ps1.
if [ -x "$ROOT/.tools/launcher/mpack-launcher" ] && [ -f "$ROOT/.tools/launcher/mpack-launcher" ]; then
  export MPACK_LAUNCHER_BIN="$ROOT/.tools/launcher/mpack-launcher"
fi
echo "[dev] starting backend  (127.0.0.1:18872, data $DATA)"
# Record the actual long-lived processes, not go run / npm wrapper PIDs.
(cd "$ROOT/apps/server" && go build -o "$MPACK_DEV_ROOT/server" ./cmd/server) || exit 1
(cd "$ROOT/apps/server" && exec "$MPACK_DEV_ROOT/server" -addr 127.0.0.1:18872 -data "$DATA" \
  > "$LOGDIR/server.log" 2>&1) &
server_pid=$!
dev_record server "$server_pid" || { kill "$server_pid" 2>/dev/null; exit 1; }

# 无鉴权模式（用户 2026-10-03 定调）：本机单用户 IDE，前后端都只监听回环，
# 不再需要写令牌 —— 曾经那条「前端怎么拿到令牌」的链路本身就是 401 的根源。
echo "[dev] starting frontend (vite, 127.0.0.1:5271)"
# 唯一前端入口 = apps/web3（IDE 式单页，docs/active/design/web3-ide-shell-v3.md）。
# 不传 --host：交给 vite.config.ts 的 server.host（回环），命令行会覆盖它。
(cd "$ROOT/apps/web3" && exec node ./node_modules/vite/bin/vite.js \
  > "$LOGDIR/web.log" 2>&1) &
web_pid=$!
dev_record web "$web_pid" || { kill "$web_pid" "$server_pid" 2>/dev/null; exit 1; }

ready_started=$SECONDS
next_report=30
while (( SECONDS - ready_started < 300 )); do
  if ! kill -0 "$server_pid" 2>/dev/null || ! kill -0 "$web_pid" 2>/dev/null; then break; fi
  srv="$(curl -s -m 2 -o /dev/null -w '%{http_code}' --noproxy '*' http://127.0.0.1:18872/api/health 2>/dev/null)"
  if [ "$srv" = "200" ] && curl -fsS -m 2 --noproxy '*' -o /dev/null http://127.0.0.1:5271/ 2>/dev/null; then
    echo "[dev] backend  ready  http://127.0.0.1:18872"
    echo "[dev] frontend ready  http://127.0.0.1:5271"
    echo "[dev] logs: $LOGDIR"
    echo "[dev] stop: scripts/dev-stop.sh"
    exit 0
  fi
  if (( SECONDS - ready_started >= next_report )); then
    if grep 'startup_phase=' "$LOGDIR/server.log" | tail -1 | grep -q 'startup_phase=database_check '; then
      echo "[dev] 正在检查本机数据库，已等待 $((SECONDS - ready_started)) 秒。"
    else
      echo "[dev] 正在等待服务就绪，已等待 $((SECONDS - ready_started)) 秒。"
    fi
    next_report=$((next_report + 30))
  fi
  sleep 2
done
if ! kill -0 "$server_pid" 2>/dev/null || ! kill -0 "$web_pid" 2>/dev/null; then
  echo "[dev] 开发进程已退出。请检查 $LOGDIR/server.log 和 web.log。" >&2
  exit 1
fi
phase=$(grep 'startup_phase=' "$LOGDIR/server.log" | tail -1)
case "$phase" in
  *startup_phase=database_check\ *) echo "[dev] 数据库迁移或完整性检查仍在进行。" ;;
  *) echo "[dev] 前后端仍在启动。" ;;
esac
echo "[dev] logs: $LOGDIR"
exit 1
