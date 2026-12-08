[CmdletBinding()]
param(
    [string]$Version,
    [switch]$SkipBuild,
    [string]$OutputDir = 'dist/package',
    [string]$BuildDir = 'dist/build',
    [string]$ArchivePath,
    [switch]$SkipInstall,
    [string]$AiDebugBridgePath
)

. (Join-Path $PSScriptRoot 'common.ps1')
$versionValue = Get-RepoVersion $Version
Assert-VersionSafe $versionValue
$buildPath = Get-AbsoluteRepoPath $BuildDir
$packageRoot = Get-AbsoluteRepoPath $OutputDir
if (-not $ArchivePath) { $ArchivePath = Join-Path $script:DistRoot "mpackstation-$versionValue.zip" }
$zipPath = Get-AbsoluteRepoPath $ArchivePath
$serverName = Get-NativeProgramName 'mpackstation'
$launcherName = Get-NativeProgramName 'mpack-launcher'
$packageDir = Join-Path $packageRoot "mpackstation-$versionValue"
if (Test-Path -LiteralPath $packageDir) {
    throw "Package directory already exists: $packageDir. Use a new version or output directory."
}
if (Test-Path -LiteralPath $zipPath) {
    throw "Archive already exists: $zipPath. Use a new version or archive path."
}

if (-not $SkipBuild) {
    & (Join-Path $PSScriptRoot 'build.ps1') -Version $versionValue -OutputDir $buildPath -SkipInstall:$SkipInstall
    Require-Command 'cargo'
    $cargoTarget = Join-Path $buildPath 'cargo-target'
    Push-Location $script:LauncherDir
    try {
        Invoke-Checked (Get-Command cargo).Source @('build', '--release', '--locked', '--target-dir', $cargoTarget) $script:LauncherDir
    } finally {
        Pop-Location
    }
    Copy-Item -LiteralPath (Join-Path $cargoTarget "release/$launcherName") -Destination $buildPath -Force
}
$requiredFiles = @($serverName, $launcherName, 'web/index.html', 'VERSION', 'BUILD.txt')
foreach ($file in $requiredFiles) {
    if (-not (Test-Path -LiteralPath (Join-Path $buildPath $file) -PathType Leaf)) {
        throw "Missing build output: $file in $buildPath"
    }
}
if ((Get-Content -LiteralPath (Join-Path $buildPath 'VERSION') -Raw).Trim() -cne $versionValue) {
    throw "Build version in $buildPath does not match $versionValue."
}

$bridge = if ($AiDebugBridgePath) { Get-AbsoluteRepoPath $AiDebugBridgePath } else { $null }
if ($bridge -and -not (Test-Path -LiteralPath $bridge -PathType Leaf)) {
    throw "AI debug bridge does not exist: $bridge"
}

New-Item -ItemType Directory -Force -Path $packageDir | Out-Null
foreach ($file in @($serverName, $launcherName, 'VERSION', 'BUILD.txt')) {
    Copy-Item -LiteralPath (Join-Path $buildPath $file) -Destination $packageDir
}
Copy-Item -LiteralPath (Join-Path $buildPath 'web') -Destination $packageDir -Recurse
Copy-Item -LiteralPath (Join-Path $script:RepoRoot 'LICENSE') -Destination $packageDir
if ($bridge) {
    Copy-Item -LiteralPath $bridge -Destination (Join-Path $packageDir 'mpack-ai-bridge.jar')
}
$serverCommand = if (Test-WindowsHost) { ".\$serverName" } else { "./$serverName" }
$unixMode = if (-not (Test-WindowsHost)) { 'After extraction, run chmod +x ./mpackstation ./mpack-launcher.' }
$readme = @(
    'mPackStation single-instance distribution',
    '',
    'Keep the web folder and launcher beside the server.',
    $unixMode
    "Run $serverCommand -addr 127.0.0.1:$script:ServerPort -data '<absolute-data-directory>'.",
    "Open http://127.0.0.1:$script:ServerPort in your browser.",
    'Keep the data directory separate when upgrading.',
    'AI debug requires a matching NeoForge bridge. Place mpack-ai-bridge.jar next to the launcher.',
    'The distribution excludes user data, API keys, caches, and exports.'
) | Where-Object { $null -ne $_ }
$readme = $readme -join "`n"
Set-Content -LiteralPath (Join-Path $packageDir 'README.txt') -Value $readme -NoNewline

# The baseline identity catalog is embedded in the server. The user database
# lives in the selected -data directory and must stay outside the archive.
$leaked = Get-ChildItem -LiteralPath $packageDir -Recurse -Include '*.db','*.db-*','*.sqlite*' -File
if ($leaked) { throw "Package must never contain user database files: $($leaked.FullName -join ', ')" }

Add-Type -AssemblyName System.IO.Compression.FileSystem
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $zipPath) | Out-Null
$tempZip = "$zipPath.$([Guid]::NewGuid().ToString('N')).tmp"
try {
    [IO.Compression.ZipFile]::CreateFromDirectory($packageDir, $tempZip, [IO.Compression.CompressionLevel]::Optimal, $false)
    [IO.File]::Move($tempZip, $zipPath)
} finally {
    if (Test-Path -LiteralPath $tempZip) { Remove-Item -LiteralPath $tempZip -Force }
}
Write-Host "Package complete: $zipPath"
