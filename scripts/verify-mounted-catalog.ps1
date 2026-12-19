# Offline Windows probe for TestRealPackParseAndCatalogPerformance.
# Run from a clean shell with the operator's local JAR manifest.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Manifest,
    [ValidateRange(1, 10)][int]$Runs = 3
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path
$manifestPath = (Resolve-Path -LiteralPath $Manifest).Path
$work = Join-Path $root (".tmp\mounted-probe-" + [guid]::NewGuid().ToString("N"))
$null = New-Item -ItemType Directory -Path $work
$executable = Join-Path $work "mounted.test.exe"
$settings = @{
    TEMP = $work
    TMP = $work
    GOMEMLIMIT = '672MiB'
    MPACK_REAL_PARSE_INPUTS = $manifestPath
    MPACK_REAL_KINDLING_SAMPLES = '1'
    MPACK_REAL_PARSE_EVIDENCE = '1'
    MPACK_REAL_PARSE_LIMIT = $null
    MPACK_REAL_PARSE_PHASE = $null
    MPACK_REAL_INDEX_INTERACTION = $null
    MPACK_PARSE_DIAG_NO_ROW_INVALIDATION = $null
}
$previous = @{}
Push-Location (Join-Path $root "apps\server")
try {
    foreach ($key in $settings.Keys) {
        $previous[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $settings[$key], 'Process')
    }
    Write-Output "Output $work"
    (Get-FileHash -Algorithm SHA256 -LiteralPath $manifestPath).Hash | Set-Content (Join-Path $work 'manifest.sha256')
    go test -c -o $executable ./internal/service
    if ($LASTEXITCODE -ne 0) { throw 'Go test compilation failed' }
    for ($i = 1; $i -le $Runs; $i++) {
        $prefix = Join-Path $work "run$i"
        $options = @{
            FilePath = $executable
            ArgumentList = @('-test.run=^TestRealPackParseAndCatalogPerformance$', '-test.v', '-test.timeout=300s')
            WorkingDirectory = (Resolve-Path 'internal/service').Path
            RedirectStandardOutput = "$prefix.log"
            RedirectStandardError = "$prefix.err"
            WindowStyle = 'Hidden'
            PassThru = $true
        }
        $proc = Start-Process @options
        $samples = while (!$proc.HasExited) {
            $proc.Refresh()
            [pscustomobject]@{
                at = Get-Date -Format o
                working = $proc.WorkingSet64
                private = $proc.PrivateMemorySize64
                handles = $proc.HandleCount
                peak = $proc.PeakWorkingSet64
            }
            Start-Sleep -Milliseconds 100
        }
        $proc.WaitForExit()
        ConvertTo-Json -InputObject @($samples) | Set-Content -Encoding utf8 "$prefix.samples.json"
        $samples | Measure-Object -Property working,private,peak,handles -Maximum | Format-Table Property,Maximum
        $log = Get-Content -LiteralPath "$prefix.log" -Encoding utf8
        $log | Where-Object { $_ -match 'totalMs|_ms=|PASS|FAIL' }
        if ($proc.ExitCode -ne 0 -or !($log -match '^--- PASS: TestRealPackParseAndCatalogPerformance') -or !($log -match 'reopen_appended_bytes=0')) {
            throw "Probe failed or incomplete. Inspect $prefix.log and $prefix.err"
        }
        $proc.Dispose()
    }
} finally {
    Pop-Location
    foreach ($key in $previous.Keys) {
        [Environment]::SetEnvironmentVariable($key, $previous[$key], 'Process')
    }
}
