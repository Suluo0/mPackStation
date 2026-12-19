# Runs without launching, stopping or resetting a developer's services.
. (Join-Path $PSScriptRoot 'common.ps1')
$previous = $env:MPACK_DEV_DATA
try {
    $env:MPACK_DEV_DATA = Join-Path $script:RepoRoot 'unexpected-override'
    $expected = Join-Path $script:RepoRoot '.tmp/dev-local/data'
    if ((Get-DevDataDir) -ne $expected) { throw 'Inherited data directory escaped the worktree.' }
    $rejected = $false
    try { Get-DevDataDir -Requested $env:MPACK_DEV_DATA | Out-Null } catch { $rejected = $true }
    if (-not $rejected) { throw 'External data directory accepted.' }
    $current = Get-Process -Id $PID
    $record = @{pid = $PID; root = $script:RepoRoot; started = $current.StartTime.ToFileTimeUtc()}
    if (-not (Get-DevOwner $record)) { throw 'Valid process owner rejected.' }
    $record.started++
    if (Get-DevOwner $record) { throw 'Stale PID accepted.' }
    $record.started--
    $record.root = $env:MPACK_DEV_DATA
    if (Get-DevOwner $record) { throw 'Foreign process owner accepted.' }
    # Exercise the same preflight with a synthetic root. Never make a link
    # in the real development data or logs.
    $original = $script:DevRoot
    $scratch = Join-Path $script:RepoRoot ('.tmp/dev-test-' + [Guid]::NewGuid().ToString('N'))
    $source = Join-Path $scratch 'source.txt'
    $data = Join-Path $scratch 'data'
    $link = Join-Path $data 'mpackstation.db-wal'
    New-Item -ItemType Directory -Path $data | Out-Null
    try {
        $script:DevRoot = $scratch
        Set-Content -LiteralPath $source -Value 'untouched'
        Assert-DevPaths
        New-Item -ItemType HardLink -Path $link -Target $source | Out-Null
        $rejected = $false
        try { Assert-DevPaths } catch {
            if (-not $_.Exception.Message.Contains($link)) { throw }
            $rejected = $true
        }
        if (-not $rejected) { throw 'Hard-linked SQLite sidecar accepted.' }
        if ((Get-Content -LiteralPath $source) -ne 'untouched') { throw 'Preflight modified a linked file.' }
    } finally {
        $script:DevRoot = $original
        foreach ($file in @($link, $source)) {
            if (Test-Path -LiteralPath $file -PathType Leaf) { Remove-Item -LiteralPath $file }
        }
        [IO.Directory]::Delete($data)
        [IO.Directory]::Delete($scratch)
    }
    Write-Host 'Worktree paths and ownership verified.'
} finally {
    $env:MPACK_DEV_DATA = $previous
}
