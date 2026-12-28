# Builds Pixel to Structure Windows executables (GUI tray + CLI).
param(
    [string]$Version = "0.1.0",
    [string]$OutDir = "bin"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

Write-Host "Running gofmt check..."
gofmt -l .

Write-Host "Running go vet..."
go vet ./...

Write-Host "Running tests..."
go test -v ./...

Write-Host "Building GUI tray executable ($OutDir\pixel.exe)..."
go build -trimpath -ldflags "-s -w -H=windowsgui -X github.com/yashrajsd/pissel/internal/app.Version=$Version" -o (Join-Path $OutDir "pixel.exe") ./cmd/pixel

Write-Host "Building CLI executable ($OutDir\pixel-cli.exe)..."
go build -trimpath -ldflags "-s -w -X github.com/yashrajsd/pissel/internal/app.Version=$Version" -o (Join-Path $OutDir "pixel-cli.exe") ./cmd/pixel

Write-Host "Build complete:"
Get-Item (Join-Path $OutDir "pixel.exe"), (Join-Path $OutDir "pixel-cli.exe") | Select-Object Name, Length, LastWriteTime
