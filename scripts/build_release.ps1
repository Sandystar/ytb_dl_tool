$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $repoRoot

$verMatch = Select-String -Path "internal\version\version.go" -Pattern 'const\s+Version\s*=\s*"([^"]+)"'
if (-not $verMatch) {
    throw "Cannot parse Version constant from internal\version\version.go"
}
$version = $verMatch.Matches[0].Groups[1].Value
Write-Host "==> Building YTB Studio Deck Release $version" -ForegroundColor Cyan

Write-Host "[1/5] Building Vue 3 frontend..." -ForegroundColor Yellow
Push-Location "frontend"
try {
    if (-not (Test-Path "node_modules")) {
        & npm.cmd ci
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }
    & npm.cmd run build
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}

Write-Host "[2/5] Running Go unit tests..." -ForegroundColor Yellow
& go test ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[3/5] Preparing clean dist directory & cleaning root binaries..." -ForegroundColor Yellow
Get-ChildItem -Path $repoRoot -Filter "*.exe" -File -ErrorAction SilentlyContinue | Remove-Item -Force
if (Test-Path "dist") {
    Remove-Item -Path "dist" -Recurse -Force
}
New-Item -ItemType Directory -Force -Path "dist" | Out-Null

Write-Host "[4/5] Compiling portable Windows Desktop executable..." -ForegroundColor Yellow
& go build -trimpath -ldflags="-s -w -H windowsgui" -tags "desktop,production" -o "dist\ytb-dl-desktop.exe" ./cmd/desktop
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[5/5] Copying data.sample -> dist\data and creating ytb_dl_tool-$version.zip..." -ForegroundColor Yellow
Copy-Item -Path "data.sample" -Destination "dist\data" -Recurse -Force
$zipPath = Join-Path (Resolve-Path "dist").Path "ytb_dl_tool-$version.zip"
Compress-Archive -Path "dist\ytb-dl-desktop.exe", "dist\data" -DestinationPath $zipPath -Force

Write-Host "==> Release package ready: $zipPath" -ForegroundColor Green
