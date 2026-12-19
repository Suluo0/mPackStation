[CmdletBinding()]
param(
    [int]$WebPort = 5271,
    [int]$ServerPort = 18872,
    [string]$DataDir,
    [string]$Proxy
)

# mPackStation dev（Windows）：一键启动唯一标准服务（后端 18872 + 前端 5271，AGENTS.md 定稿）。
# 与 scripts/dev.sh 对齐：同一套端口、同一条数据目录口径、同样的代理存活检测。
if ($WebPort -ne 5271 -or $ServerPort -ne 18872) {
    throw 'Development requires frontend 5271 and backend 18872 on loopback.'
}
. (Join-Path $PSScriptRoot 'common.ps1')
$go = Get-GoCommand
$npm = Get-NpmCommand

$DataDir = Get-DevDataDir -Requested $DataDir
if ((Test-Path -LiteralPath $DataDir -PathType Container) -and
    -not (Test-Path -LiteralPath (Join-Path $DataDir "mpackstation.db") -PathType Leaf) -and
    (Get-ChildItem -LiteralPath $DataDir -Force | Select-Object -First 1)) {
    throw "mpackstation.db is missing from a nonempty data directory. Existing files were preserved."
}
if (-not (Test-Path -LiteralPath $DataDir)) {
    New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
}
$dataPath = (Resolve-Path -LiteralPath $DataDir).Path

$logDir = Join-Path $script:DevRoot 'logs'
foreach ($name in @('server','web')) {
    $ownerPath = Join-Path $logDir "$name.owner.json"
    if (-not (Test-Path -LiteralPath $ownerPath -PathType Leaf)) { continue }
    $owner = Get-DevOwner (Get-Content -LiteralPath $ownerPath -Raw | ConvertFrom-Json)
    if ($owner) {
        Write-Host "[dev] 当前工作树的 $name 正在启动或运行（PID $($owner.Id)）。查看 $logDir 中的日志。"
        return
    }
}
Assert-PortFree $WebPort
Assert-PortFree $ServerPort
New-Item -ItemType Directory -Force -Path $logDir | Out-Null

# ── 代理透传（带存活检测）──────────────────────────────────────────────
# 后端要访问 Modrinth / CurseForge 才能搜索、解析依赖。两头的坑都踩过：
#   1) 不透传 —— 后端环境里没有 proxy 变量，平台全不可达，看着像「代码改坏了」；
#   2) 透传了一个已经死掉的代理 —— Go 的 transport 会一直走它，症状与断网一致。
# 所以先探测代理是否真的活着，死的直接剥离。
$sysProxy = $Proxy
if (-not $sysProxy) { $sysProxy = $env:HTTPS_PROXY }
if (-not $sysProxy) { $sysProxy = $env:HTTP_PROXY }
if ($sysProxy) {
    $alive = $false
    try {
        $null = Invoke-WebRequest -Uri 'https://api.modrinth.com' -Proxy $sysProxy -TimeoutSec 5 -UseBasicParsing
        $alive = $true
    } catch {
        # 4xx/5xx 也算代理活着（说明链路通）
        if ($_.Exception.PSObject.Properties['Response'] -and $_.Exception.Response) { $alive = $true }
    }
    if ($alive) {
        $env:HTTP_PROXY = $sysProxy
        $env:HTTPS_PROXY = $sysProxy
        if (-not $env:NO_PROXY) { $env:NO_PROXY = '127.0.0.1,localhost' }
        Write-Host "[dev] 已启用代理。"
    } else {
        Remove-Item Env:HTTP_PROXY, Env:HTTPS_PROXY -ErrorAction SilentlyContinue
        Write-Host "[dev] WARNING: 代理没有响应，已移除代理环境变量再启动后端。" -ForegroundColor Yellow
    }
}

$serverLog = Join-Path $logDir 'server.log'
$serverError = Join-Path $logDir 'server.error.log'
$webLog = Join-Path $logDir 'web.log'
$webError = Join-Path $logDir 'web.error.log'

# 启动器内核：仓库内 .tools/launcher/mpack-launcher.exe。找到就显式传给后端
# （MPACK_LAUNCHER_BIN 优先级最高）；找不到只影响启动器任务，其余能力照常。
$launcherExe = Get-LauncherExePath
if (Test-Path -LiteralPath $launcherExe) {
    $env:MPACK_LAUNCHER_BIN = $launcherExe
    Write-Host "[dev] launcher: $launcherExe"
} else {
    Write-Host "[dev] WARNING: 未找到启动器内核 $launcherExe —— 安装/启动任务会返回 503。" -ForegroundColor Yellow
    Write-Host "[dev]          编译它: pwsh scripts/build-launcher.ps1" -ForegroundColor Yellow
}

Write-Host "[dev] starting backend  (go run, 127.0.0.1:$ServerPort, data $dataPath)"
$serverArgs = @('run', './cmd/server', '-addr', "127.0.0.1:$ServerPort", '-data', "`"$dataPath`"")

# 无鉴权模式（2026-10-03 定调）：本机单用户 IDE，前后端都只监听回环。
# 不传 --host：交给 vite.config.ts 的 server.host，命令行会覆盖它。
Write-Host "[dev] starting frontend (vite, 127.0.0.1:$WebPort)"
$webArgs = @('run', 'dev')

$oldRoot = $env:MPACK_DEV_ROOT
$oldDebug = $env:MPACK_AI_DEBUG_DIR
try {
    $env:MPACK_DEV_ROOT = $script:DevRoot
    $env:MPACK_AI_DEBUG_DIR = Join-Path $script:DevRoot 'ai-debug'
    $server = Start-Process -FilePath $go -ArgumentList $serverArgs -WorkingDirectory $script:ServerDir -RedirectStandardOutput $serverLog -RedirectStandardError $serverError -WindowStyle Hidden -PassThru
    Save-DevOwner 'server' $server
} finally {
    $env:MPACK_DEV_ROOT = $oldRoot
    $env:MPACK_AI_DEBUG_DIR = $oldDebug
}
$web = Start-Process -FilePath $npm -ArgumentList $webArgs -WorkingDirectory $script:WebDir -RedirectStandardOutput $webLog -RedirectStandardError $webError -WindowStyle Hidden -PassThru
Save-DevOwner 'web' $web

# Wait for real readiness instead of declaring success at spawn time.
$serverReady = $false
$webReady = $false
# Large local catalogs can need over 90 seconds for compilation and SQLite
# integrity checks. Keep the checks intact and report progress while waiting.
$timer = [Diagnostics.Stopwatch]::StartNew()
$nextReport = 30
while ($timer.Elapsed.TotalSeconds -lt 300 -and -not ($serverReady -and $webReady)) {
    if ($server.HasExited -or $web.HasExited) { break }
    if (-not $serverReady) {
        try {
            $resp = Invoke-WebRequest -Uri "http://127.0.0.1:$ServerPort/api/health" -TimeoutSec 2 -UseBasicParsing
            if ($resp.StatusCode -eq 200) { $serverReady = $true }
        } catch { }
    }
    if (-not $webReady) {
        try {
            $resp = Invoke-WebRequest -Uri "http://127.0.0.1:$WebPort/" -TimeoutSec 2 -UseBasicParsing
            if ($resp.StatusCode -eq 200) { $webReady = $true }
        } catch { }
    }
    if (-not ($serverReady -and $webReady) -and $timer.Elapsed.TotalSeconds -ge $nextReport) {
        $phase = Get-Content -LiteralPath $serverLog -Tail 50 -ErrorAction SilentlyContinue |
            Select-String 'startup_phase=' | Select-Object -Last 1
        if ($phase -match 'startup_phase=database_check\b') {
            Write-Host "[dev] 正在检查本机数据库，已等待 $([int]$timer.Elapsed.TotalSeconds) 秒。"
        } else {
            Write-Host "[dev] 正在等待服务就绪，已等待 $([int]$timer.Elapsed.TotalSeconds) 秒。"
        }
        $nextReport += 30
    }
    if (-not ($serverReady -and $webReady)) { Start-Sleep -Seconds 2 }
}

if ($server.HasExited -or $web.HasExited) {
    Write-Error "开发进程已退出。请检查 $serverError 和 $webError。"
    exit 1
}
if ($serverReady -and $webReady) {
    Write-Host "[dev] 前后端已就绪。"
} else {
    $phase = Get-Content -LiteralPath $serverLog -Tail 50 -ErrorAction SilentlyContinue |
        Select-String 'startup_phase=' | Select-Object -Last 1
    if ($phase -match 'startup_phase=database_check\b') {
        Write-Host "[dev] 数据库迁移或完整性检查仍在进行。"
    } else {
        Write-Host "[dev] 前后端仍在启动。"
    }
}
Write-Host "  server pid=$($server.Id)  http://127.0.0.1:$ServerPort  ready=$serverReady"
Write-Host "  web    pid=$($web.Id)  http://127.0.0.1:$WebPort  ready=$webReady"
Write-Host "Logs: $logDir"
Write-Host "Stop with: scripts/dev-stop.ps1"
if (-not ($serverReady -and $webReady)) { exit 1 }
