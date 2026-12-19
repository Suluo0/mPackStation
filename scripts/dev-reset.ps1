[CmdletBinding(SupportsShouldProcess)]
param(
    [string]$DataDir,
    [string]$ProjectsDir,
    [switch]$KeepData,
    [switch]$KeepProjects
)

# Archive whole directories, including WAL siblings. A backup inside data/
# would cause the missing-primary-database preflight to refuse the next start.
. (Join-Path $PSScriptRoot 'common.ps1')
$DataDir = Get-DevDataDir -Requested $DataDir
$localProjects = Join-Path $script:DevRoot 'projects'
if ($ProjectsDir -and [IO.Path]::GetFullPath($ProjectsDir) -ne $localProjects) {
    throw "Development projects must stay in $localProjects"
}
$targets = @()
if (-not $KeepData) { $targets += $DataDir }
if (-not $KeepProjects) { $targets += $localProjects }
$existing = @($targets | Where-Object { Test-Path -LiteralPath $_ -PathType Container })
if (-not $existing.Count -or -not $PSCmdlet.ShouldProcess(($existing -join ', '), 'Stop local development services and archive')) { return }
& (Join-Path $PSScriptRoot 'dev-stop.ps1')
Assert-DevPaths
$archive = Join-Path $script:DevRoot ('archive/' + (Get-Date -Format 'yyyyMMdd-HHmmss-fffffff'))
New-Item -ItemType Directory -Path $archive | Out-Null
foreach ($target in $existing) {
    $resolved = (Resolve-Path -LiteralPath $target).Path
    if ($resolved -ne $target -or (Split-Path -Parent $resolved) -ne $script:DevRoot) {
        throw "Unexpected archive source: $resolved"
    }
    Move-Item -LiteralPath $resolved -Destination $archive
}
Write-Host "[reset] archived in $archive"
