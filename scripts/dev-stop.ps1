[CmdletBinding()]
param(
    # Kept for older callers. A listening port alone never establishes ownership.
    [switch]$ByPort
)

. (Join-Path $PSScriptRoot 'common.ps1')
Assert-DevPaths
foreach ($name in @('web','server')) {
    $path = Join-Path $script:DevRoot "logs/$name.owner.json"
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { continue }
    $record = Get-Content -LiteralPath $path -Raw | ConvertFrom-Json
    $owner = Get-DevOwner $record
    if ($owner) {
        $owner.Kill($true)
        if (-not $owner.WaitForExit(10000)) { throw "Failed to stop $name." }
        Write-Host "[dev] stopped $name (PID $($owner.Id))"
    } else {
        Write-Host "[dev] $name stopped or ownership expired. No process terminated."
    }
    Remove-Item -LiteralPath $path
}
foreach ($port in @($script:ServerPort,$script:WebPort)) {
    Assert-PortFree $port
}
Write-Host 'mPackStation local development services stopped.'
