param(
    [Parameter(Mandatory)][string]$RuntimeDir,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$Output,
    [string]$JavaHome = $env:JAVA_HOME
)

$ErrorActionPreference = 'Stop'
$runtime = (Resolve-Path -LiteralPath $RuntimeDir).Path
$libraries = Join-Path $runtime 'libraries'
$metadata = Get-Content -Raw -LiteralPath (Join-Path $runtime "versions/$Version/$Version.json") | ConvertFrom-Json
$paths = @($metadata.libraries | ForEach-Object {
    if ($_.downloads.artifact.path) { Join-Path $libraries $_.downloads.artifact.path }
} | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -Unique)
$paths += @(
    (Join-Path $libraries 'net/minecraft/client/1.21.1-20240808.144430/client-1.21.1-20240808.144430-srg.jar'),
    (Join-Path $libraries 'net/neoforged/neoforge/21.1.247/neoforge-21.1.247-universal.jar')
)
$outputPath = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Output)
$build = Join-Path ([IO.Path]::GetTempPath()) "mpack-ai-bridge-$([Guid]::NewGuid())"
$classes = Join-Path $build 'classes'
New-Item -ItemType Directory -Path $classes -Force | Out-Null
try {
    $javac = if ($JavaHome) { Join-Path $JavaHome 'bin/javac.exe' } else { 'javac' }
    $jar = if ($JavaHome) { Join-Path $JavaHome 'bin/jar.exe' } else { 'jar' }
    $sources = @(Get-ChildItem -LiteralPath (Join-Path $PSScriptRoot 'src') -Recurse -Filter '*.java' | ForEach-Object FullName)
    & $javac --release 21 -encoding UTF-8 -proc:none -classpath ($paths -join [IO.Path]::PathSeparator) -d $classes @sources
    if ($LASTEXITCODE -ne 0) { throw "Debug bridge compilation failed ($LASTEXITCODE)" }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $outputPath) | Out-Null
    & $jar --create --file $outputPath -C $classes . -C (Join-Path $PSScriptRoot 'resources') .
    if ($LASTEXITCODE -ne 0) { throw "Debug bridge packaging failed ($LASTEXITCODE)" }
    Write-Output $outputPath
} finally {
    $resolvedBuild = (Resolve-Path -LiteralPath $build).Path
    $temp = (Resolve-Path -LiteralPath ([IO.Path]::GetTempPath())).Path
    if ((Split-Path -Parent $resolvedBuild) -eq $temp -and (Split-Path -Leaf $resolvedBuild).StartsWith('mpack-ai-bridge-')) {
        Remove-Item -LiteralPath $resolvedBuild -Recurse -Force
    }
}
