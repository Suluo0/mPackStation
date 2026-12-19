param(
    [Parameter(Mandatory)][string]$RuntimeDir,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$Output,
    [string]$JavaHome = $env:JAVA_HOME
)

$ErrorActionPreference = 'Stop'
$runtime = (Resolve-Path -LiteralPath $RuntimeDir).Path
$libraries = Join-Path $runtime 'libraries'
if ($Version -notmatch '^neoforge-(21\.1\.\d+(?:-beta)?)$') {
    throw 'The debug bridge requires a NeoForge 21.1 runtime.'
}
$loader = $Matches[1]
$metadata = Get-Content -Raw -LiteralPath (Join-Path $runtime "versions/$Version/$Version.json") | ConvertFrom-Json
# NeoForge profiles created by the official installer omit inherited libraries
# (including Brigadier and DataFixerUpper). Some launchers already merge them.
$deps = @($metadata.libraries)
if ($metadata.inheritsFrom) {
    if ($metadata.inheritsFrom -ne '1.21.1') { throw 'Expected Minecraft 1.21.1 as the base profile.' }
    $base = Get-Content -Raw -LiteralPath (Join-Path $runtime 'versions/1.21.1/1.21.1.json') | ConvertFrom-Json
    $deps += $base.libraries
}
$paths = @($deps | ForEach-Object {
    $relative = $_.downloads.artifact.path
    if ($relative) {
        if ($relative -notmatch '^[a-zA-Z0-9_.+/-]+\.jar$' -or $relative -match '(^|/)\.\.(/|$)' -or [IO.Path]::IsPathRooted($relative)) {
            throw "Invalid library path in profile: $relative"
        }
        Join-Path $libraries $relative
    }
} | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } | Select-Object -Unique)
$paths += @(
    (Join-Path $libraries 'net/minecraft/client/1.21.1-20240808.144430/client-1.21.1-20240808.144430-srg.jar'),
    (Join-Path $libraries "net/neoforged/neoforge/$loader/neoforge-$loader-universal.jar")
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
