$ErrorActionPreference = 'Stop'
$serverDir = Join-Path $PSScriptRoot '..\..\apps\server'
Push-Location $serverDir
try {
    $files = Get-ChildItem 'internal\httpapi' -Filter '*.go' -File -Recurse | Where-Object { $_.Name -notlike '*_test.go' }
    $forbidden = 'database/sql|mpackstation/internal/(provider|task|store|blobstore)'
    $violations = foreach ($file in $files) {
        Select-String -Path $file.FullName -Pattern $forbidden | ForEach-Object {
            '{0}:{1}: {2}' -f $file.Name, $_.LineNumber, $_.Line.Trim()
        }
    }
    if ($violations) { throw "httpapi infrastructure dependency detected:`n$($violations -join "`n")" }
    Write-Output 'httpapi dependency boundary: passed'
} finally {
    Pop-Location
}
