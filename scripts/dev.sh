#!/usr/bin/env bash
# mPackStation dev：一键启动唯一标准服务（后端 18872 + 前端 5271，AGENTS.md 定稿）。
# macOS / Linux；Windows 用 scripts/dev.ps1（同端口、同数据目录口径，2026-10-05 对齐）。
set -u

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DATA=/tmp/mpack-data          # 唯一开发数据目录（空库可直接跑，迎新流程会引导建包）
if [ -d "$DATA" ] && [ ! -f "$DATA/mpackstation.db" ] && [ -n "$(find "$DATA" -mindepth 1 -maxdepth 1 -print -quit)" ]; then
  echo "[dev] mpackstation.db is missing from a nonempty data directory. Existing files were preserved." >&2
  exit 1
fi
LOGDIR="$ROOT/.tmp/dev"
for owner_file in "$DATA/server.lock" "$LOGDIR/server.pid" "$LOGDIR/web.pid"; do
  if [ -f "$owner_file" ]; then
    owner_pid=""
    read -r owner_pid < "$owner_file" || :
    case "$owner_pid" in
      ''|*[!0-9]*) ;;
      *) if [ "$owner_pid" -gt 0 ] && kill -0 "$owner_pid" 2>/dev/null; then
           echo "[dev] 当前开发实例正在启动或运行（PID $owner_pid）。查看 $LOGDIR 中的日志。"
           exit 0
         fi ;;
    esac
  fi
done
mkdir -p "$LOGDIR"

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
    echo "[dev] proxy: $HTTPS_PROXY  (NO_PROXY=$NO_PROXY)"
  else
    unset HTTP_PROXY HTTPS_PROXY http_proxy https_proxy ALL_PROXY all_proxy
    echo "[dev] WARNING: 检测到代理 $sys_proxy 但它没有响应，已剥离代理环境变量再启动后端" \
         "（直连平台；如果你确实需要走代理，请先把代理拉起来）"
  fi
fi

echo "[dev] starting backend  (go run, 127.0.0.1:18872, data $DATA)"
(cd "$ROOT/apps/server" && exec go run ./cmd/server -addr 127.0.0.1:18872 -data "$DATA" \
  > "$LOGDIR/server.log" 2>&1) &
server_pid=$!
printf "%s\n" "$server_pid" > "$LOGDIR/server.pid"

# 无鉴权模式（用户 2026-10-03 定调）：本机单用户 IDE，前后端都只监听回环，
# 不再需要写令牌 —— 曾经那条「前端怎么拿到令牌」的链路本身就是 401 的根源。
echo "[dev] starting frontend (vite, 127.0.0.1:5271)"
# 唯一前端入口 = apps/web3（IDE 式单页，docs/active/design/web3-ide-shell-v3.md）。
# 不传 --host：交给 vite.config.ts 的 server.host（回环），命令行会覆盖它。
(cd "$ROOT/apps/web3" && exec npm run dev \
  > "$LOGDIR/web.log" 2>&1) &
web_pid=$!
printf "%s\n" "$web_pid" > "$LOGDIR/web.pid"

for i in $(seq 1 45); do
  if ! kill -0 "$server_pid" 2>/dev/null || ! kill -0 "$web_pid" 2>/dev/null; then break; fi
  srv="$(curl -s -m 2 -o /dev/null -w '%{http_code}' --noproxy '*' http://127.0.0.1:18872/api/health 2>/dev/null)"
  if [ "$srv" = "200" ] && port_busy 5271; then
    echo "[dev] backend  ready  http://127.0.0.1:18872"
    echo "[dev] frontend ready  http://127.0.0.1:5271"
    echo "[dev] logs: $LOGDIR"
    echo "[dev] stop: scripts/dev-stop.sh"
    exit 0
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
