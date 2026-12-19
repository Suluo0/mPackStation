# Shared, side-effect-light helpers for repository PowerShell entrypoints.
[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$script:RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$script:ServerDir = Join-Path $script:RepoRoot 'apps/server'
# 唯一前端入口 = apps/web3（IDE 式单页）。apps/web、apps/web2 是已退役的旧前端，
# 端口/鉴权口径都已作废，不要再指过去（2026-10-05 对齐 AGENTS.md）。
$script:WebDir = Join-Path $script:RepoRoot 'apps/web3'
$script:LauncherDir = Join-Path $script:RepoRoot 'launcherCore'
$script:DistRoot = Join-Path $script:RepoRoot 'dist'

$script:DevRoot = Join-Path $script:RepoRoot '.tmp/dev-local'

# Check each ancestor before accessing descendants. An old junction must not
# redirect startup, logs or reset into a different checkout.
function Assert-DevPaths {
    foreach ($path in @((Join-Path $script:RepoRoot '.tmp'), $script:DevRoot) +
        @('data','projects','config','logs','ai-debug','archive',
          'data/blobs','data/cache','data/logs','data/run-sessions','data/tmp','data/vcs-export') |
        ForEach-Object { if ([IO.Path]::IsPathRooted($_)) { $_ } else { Join-Path $script:DevRoot $_ } }) {
        try { $item = Get-Item -LiteralPath $path -Force -ErrorAction Stop }
        catch [System.Management.Automation.ItemNotFoundException] { continue }
        if (-not $item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Expected a local directory, found an unsafe path: $path"
        }
    }
    # A local directory can contain a linked SQLite sidecar or redirected
    # stdout file. Check the actual names before reading or truncating them.
    foreach ($file in @('data/mpackstation.db','data/mpackstation.db-wal','data/mpackstation.db-shm',
        'data/mpackstation.db-journal','data/server.lock','config/config.toml','config/appsettings.json',
        'config/secrets.json','config/secretbox.key','logs/server.log','logs/server.error.log',
        'logs/server.owner.json','logs/web.log','logs/web.error.log','logs/web.owner.json')) {
        $path = Join-Path $script:DevRoot $file
        try { $item = Get-Item -LiteralPath $path -Force -ErrorAction Stop }
        catch [System.Management.Automation.ItemNotFoundException] { continue }
        if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or
            $item.LinkType -eq 'HardLink') {
            throw "Expected a local file, found an unsafe path: $path"
        }
    }
}

function Get-DevDataDir {
    param([string]$Requested)
    $local = Join-Path $script:DevRoot 'data'
    if ($Requested -and [IO.Path]::GetFullPath($Requested) -ne $local) {
        throw "Development data must stay in $local"
    }
    Assert-DevPaths
    return $local
}

function Get-DevOwner {
    param([Parameter(Mandatory)]$Record)
    if ($Record.root -ne $script:RepoRoot -or $Record.pid -le 0) { return }
    $owner = Get-Process -Id $Record.pid -ErrorAction SilentlyContinue
    if ($owner -and $owner.StartTime -and $owner.StartTime.ToFileTimeUtc() -eq [long]$Record.started) {
        return $owner
    }
}

function Save-DevOwner {
    param([string]$Name, [System.Diagnostics.Process]$Process)
    $record = @{root=$script:RepoRoot; pid=$Process.Id; started=$Process.StartTime.ToFileTimeUtc()}
    $record | ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $script:DevRoot "logs/$Name.owner.json")
}

# 后端 / 前端 标准端口（AGENTS.md 定稿，勿散落成字面量）。
$script:ServerPort = 18872
$script:WebPort = 5271

# 开发脚本通过 MPACK_LAUNCHER_BIN 使用当前工作树编译的启动器。
function Get-LauncherExePath {
    return (Join-Path $script:RepoRoot '.tools/launcher/mpack-launcher.exe')
}

function Get-AbsoluteRepoPath {
    param([Parameter(Mandatory)][string]$Path)
    if ([IO.Path]::IsPathRooted($Path)) { return [IO.Path]::GetFullPath($Path) }
    return [IO.Path]::GetFullPath((Join-Path $script:RepoRoot $Path))
}

function Test-WindowsHost {
    return [Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT
}

function Get-NativeProgramName {
    param([Parameter(Mandatory)][string]$Name)
    if (Test-WindowsHost) { return "$Name.exe" }
    return $Name
}

function Require-Command {
    param([Parameter(Mandatory)][string]$Name)
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "Required command '$Name' was not found. Install it or add it to PATH."
    }
}

function Get-GoCommand {
    $bundled = Join-Path $script:RepoRoot '.tools/go/bin/go.exe'
    if (Test-Path -LiteralPath $bundled) { return $bundled }
    Require-Command 'go'
    return (Get-Command 'go').Source
}

function Get-GoFmtCommand {
    $bundled = Join-Path $script:RepoRoot '.tools/go/bin/gofmt.exe'
    if (Test-Path -LiteralPath $bundled) { return $bundled }
    Require-Command 'gofmt'
    return (Get-Command 'gofmt').Source
}

function Get-NpmCommand {
    if (Get-Command 'npm.cmd' -ErrorAction SilentlyContinue) {
        return (Get-Command 'npm.cmd').Source
    }
    Require-Command 'npm'
    return (Get-Command 'npm').Source
}

function Get-RepoVersion {
    param([string]$Requested)
    if ($Requested) { return $Requested }
    if ($env:MPACK_VERSION) { return $env:MPACK_VERSION }
    return '0.1.0-dev'
}

function Assert-VersionSafe {
    param([Parameter(Mandatory)][string]$Value)
    if ($Value -notmatch '^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$') {
        throw "Version must contain only letters, digits, '.', '_' or '-' and be at most 64 characters."
    }
}

function Get-GitCommit {
    try {
        $commit = (& git -C $script:RepoRoot rev-parse HEAD 2>$null).Trim()
        if ($commit) { return $commit }
    } catch { }
    return 'unknown'
}

function Invoke-Checked {
    param(
        [Parameter(Mandatory)][string]$FilePath,
        [Parameter(Mandatory)][string[]]$ArgumentList,
        [Parameter(Mandatory)][string]$WorkingDirectory
    )
    & $FilePath @ArgumentList
    if ($LASTEXITCODE -ne 0) {
        throw "Command failed ($LASTEXITCODE): $FilePath $($ArgumentList -join ' ')"
    }
}

function Assert-PortFree {
    param([Parameter(Mandatory)][int]$Port)
    $connections = Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue
    if ($connections) {
        $owners = ($connections | Select-Object -ExpandProperty OwningProcess -Unique) -join ', '
        throw "Port $Port is already in use by process $owners. No existing process was stopped."
    }
}
