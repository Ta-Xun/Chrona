[CmdletBinding()]
param(
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z][0-9A-Za-z.-]*)?$')]
    [string]$Version = '1.0.2',
    [string]$OutputDirectory = ''
)

$ErrorActionPreference = 'Stop'
$projectRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
if ($env:OS -ne 'Windows_NT') { throw 'Build on Windows x64 with Go 1.24 or newer.' }
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go is required.' }
if (-not $OutputDirectory) { $OutputDirectory = Join-Path $projectRoot 'dist' }
$outputRoot = [IO.Path]::GetFullPath($OutputDirectory)

# Only these sources can enter a release. Local folders are never copied recursively.
$sources = @('go.mod', '.gitignore', 'README.md', 'PRIVACY.md', 'THIRD_PARTY_NOTICES.md', 'SECURITY.md', 'assets/licenses/Go-LICENSE.txt',
    '.github/ISSUE_TEMPLATE/bug_report.md', '.github/ISSUE_TEMPLATE/config.yml', '.github/workflows/windows.yml',
    'docs/PUBLISHING.md', 'docs/ADVANCED.md', 'docs/RELEASE_NOTES.md', 'docs/screenshots/README.md',
    'docs/screenshots/overview.jpg', 'docs/screenshots/reports.jpg', 'docs/screenshots/ai-chat.jpg', 'docs/screenshots/settings.jpg',
    'scripts/prepare-release.ps1', 'assets/fonts/README.md',
    'assets/fonts/ZCOOL-OFL.txt', 'assets/fonts/MarkerGothic-OFL.txt', 'assets/fonts/Shantell-OFL.txt',
    'assets/fonts/ZCOOLKuaiLe-Regular.ttf.gz', 'assets/fonts/LXGWMarkerGothic-Regular.ttf.gz',
    'assets/fonts/ShantellSans-Bold.ttf.gz', 'assets/fonts/ShantellSans-SemiBold.ttf.gz', 'monthly_report.html')
$sources += Get-ChildItem -LiteralPath $projectRoot -Filter '*.go' -File | ForEach-Object { $_.Name }
if (Test-Path -LiteralPath (Join-Path $projectRoot 'LICENSE') -PathType Leaf) { $sources += 'LICENSE' }
$sources = @($sources | Sort-Object -Unique)
$checks = @{
    'credential' = '(?i)(sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{20,}|-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY)'
    'user path' = '(?i)[A-Z]:[\\/]Users[\\/][^\\/\s]+'
    'email' = '[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}'
}
foreach ($relative in $sources) {
    $file = Join-Path $projectRoot $relative
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { throw "Missing release source: $relative" }
    if ($relative.EndsWith('.gz') -or $relative.EndsWith('.jpg')) { continue }
    $content = [IO.File]::ReadAllText($file)
    foreach ($category in $checks.Keys) {
        if ($content -match $checks[$category]) { throw "Review $category in $relative (value withheld)." }
    }
}
Write-Output "Privacy checks passed for $($sources.Count) source files."

$temporaryRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$stage = Join-Path $temporaryRoot ('Chrona-release-build-' + [guid]::NewGuid().ToString('N'))
$savedEnvironment = @{}
foreach ($name in @('CGO_ENABLED', 'GOOS', 'GOARCH', 'APPCLOCK_GUI_TEST', 'CHRONA_SMOKE_EXE', 'GOWORK')) {
    $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
$entered = $false
try {
    $sourceStage = Join-Path $stage 'source'
    $portableStage = Join-Path $stage 'portable'
    New-Item -ItemType Directory -Path $sourceStage -Force | Out-Null
    foreach ($relative in $sources) {
        $destination = Join-Path $sourceStage $relative
        New-Item -ItemType Directory -Path (Split-Path -Parent $destination) -Force | Out-Null
        Copy-Item -LiteralPath (Join-Path $projectRoot $relative) -Destination $destination
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOWORK = 'off'
    # Interactive tests have a separate opt-in command; packaging uses headless checks.
    Remove-Item Env:APPCLOCK_GUI_TEST -ErrorAction SilentlyContinue
    Remove-Item Env:CHRONA_SMOKE_EXE -ErrorAction SilentlyContinue
    Push-Location -LiteralPath $sourceStage
    $entered = $true
    & go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go tests failed.' }
    & go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go vet failed.' }
    $binaryDirectory = Join-Path $portableStage 'bin'
    New-Item -ItemType Directory -Path $binaryDirectory -Force | Out-Null
    & go build -trimpath -buildvcs=false -ldflags '-s -w -H=windowsgui' -o (Join-Path $binaryDirectory 'Chrona.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'GUI build failed.' }
    & go build -trimpath -buildvcs=false -ldflags '-s -w' -o (Join-Path $binaryDirectory 'ChronaCLI.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'CLI build failed.' }
    # Test the exact portable executable with a fresh profile, not a test stub.
    $env:CHRONA_SMOKE_EXE = Join-Path $binaryDirectory 'Chrona.exe'
    & go test -run '^TestPortableTrayStartup$' -count=1 -v .
    if ($LASTEXITCODE -ne 0) { throw 'Portable background recording smoke test failed.' }
    Remove-Item Env:CHRONA_SMOKE_EXE
    Pop-Location
    $entered = $false
    foreach ($relative in @('README.md', 'PRIVACY.md', 'THIRD_PARTY_NOTICES.md', 'SECURITY.md', 'assets/licenses/Go-LICENSE.txt', 'docs/ADVANCED.md', 'docs/PUBLISHING.md', 'docs/RELEASE_NOTES.md',
        'docs/screenshots/README.md', 'docs/screenshots/overview.jpg', 'docs/screenshots/reports.jpg',
        'docs/screenshots/ai-chat.jpg', 'docs/screenshots/settings.jpg', 'assets/fonts/README.md',
        'assets/fonts/ZCOOL-OFL.txt', 'assets/fonts/MarkerGothic-OFL.txt', 'assets/fonts/Shantell-OFL.txt', 'LICENSE')) {
        if (-not (Test-Path -LiteralPath (Join-Path $sourceStage $relative))) { continue }
        $destination = Join-Path $portableStage $relative
        New-Item -ItemType Directory -Path (Split-Path -Parent $destination) -Force | Out-Null
        Copy-Item -LiteralPath (Join-Path $sourceStage $relative) -Destination $destination
    }
    New-Item -ItemType Directory -Path $outputRoot -Force | Out-Null
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archives = @()
    foreach ($package in @(@($portableStage, "Chrona-$Version-windows-amd64.zip"), @($sourceStage, "Chrona-$Version-source.zip"))) {
        $zip = Join-Path $outputRoot $package[1]
        $stagedZip = Join-Path $stage $package[1]
        [IO.Compression.ZipFile]::CreateFromDirectory($package[0], $stagedZip)
        Copy-Item -LiteralPath $stagedZip -Destination $zip -Force
        $archives += Get-Item -LiteralPath $zip
    }
    # Exercise extraction too: Unicode and spaces catch fragile portable paths.
    $extractStage = Join-Path $stage '解压验证 Portable'
    [IO.Compression.ZipFile]::ExtractToDirectory((Join-Path $outputRoot "Chrona-$Version-windows-amd64.zip"), $extractStage)
    $env:CHRONA_SMOKE_EXE = Join-Path $extractStage 'bin/Chrona.exe'
    Push-Location -LiteralPath $sourceStage
    $entered = $true
    & go test -run '^TestPortableTrayStartup$' -count=1 -v .
    if ($LASTEXITCODE -ne 0) { throw 'Extracted ZIP background recording smoke test failed.' }
    Pop-Location
    $entered = $false
    Remove-Item Env:CHRONA_SMOKE_EXE
    $sums = $archives | ForEach-Object { (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + $_.Name }
    [IO.File]::WriteAllLines((Join-Path $outputRoot 'SHA256SUMS.txt'), [string[]]$sums, [Text.Encoding]::ASCII)
    $archives | Select-Object Name, Length
    Write-Output "Release files: $outputRoot"
} finally {
    if ($entered) { Pop-Location }
    foreach ($name in $savedEnvironment.Keys) { [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name], 'Process') }
    $resolvedStage = [IO.Path]::GetFullPath($stage)
    if (([IO.Path]::GetDirectoryName($resolvedStage) -eq $temporaryRoot.TrimEnd('\')) -and
        ([IO.Path]::GetFileName($resolvedStage) -match '^Chrona-release-build-[a-f0-9]{32}$') -and
        (Test-Path -LiteralPath $resolvedStage)) {
        Remove-Item -LiteralPath $resolvedStage -Recurse -Force
    }
}
