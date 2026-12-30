# Build a versioned Windows installer. Publishing requires an explicit -Publish.
param(
 [Parameter(Mandatory=$true)][ValidatePattern('^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$')][string]$Version,
 [switch]$Publish
)
$ErrorActionPreference='Stop'
Push-Location (Join-Path $PSScriptRoot '..')
try {
 $env:CGO_ENABLED='0'
 $env:GOOS='windows'
 $env:GOARCH='amd64'
 $compiler='bin/setup-tools/compiler/ISCC.exe'
 if (!(Test-Path $compiler)) {$compiler=(Get-Command ISCC.exe).Source}
 if (!(Test-Path bin/Pixel-GPU/voices/model.int8.onnx)) {throw 'Prepare the existing Windows voice bundle in bin/Pixel-GPU/voices first.'}
 if ($Publish) {
   $dirty=git status --porcelain
   if ($LASTEXITCODE -or $dirty) {throw 'Commit release changes before publishing.'}
   $commit=git rev-parse HEAD
   if ($LASTEXITCODE) {throw 'Cannot resolve release commit.'}
   git ls-remote --exit-code origin "refs/tags/v$Version"
   if ($LASTEXITCODE -ne 2) {throw 'Tag already exists or remote unavailable. Choose a new version.'}
 }
 go test ./cmd/... ./internal/... ./pkg/... ./tests/...
 if ($LASTEXITCODE) {throw 'Tests failed.'}
 go build -trimpath -ldflags "-s -w -H=windowsgui -X github.com/yashrajsd/pissel/internal/app.Version=$Version" -o bin/Pixel-GPU/Pixel.exe ./cmd/pixel
 if ($LASTEXITCODE) {throw 'Build failed.'}
 & $compiler "/DPisselVersion=$Version" /Q installer/pissel.iss
 if ($LASTEXITCODE) {throw 'Installer compilation failed.'}
 $asset='bin/Pissel-Setup-x64.exe'
 Get-FileHash $asset -Algorithm SHA256
 if ($Publish) {
   gh release create "v$Version" $asset --repo yashrajsd/Pissel-SS --target $commit --title "Pissel v$Version" --generate-notes --latest
   if ($LASTEXITCODE) {throw 'GitHub release failed. Check GitHub CLI authentication and that the commit has been pushed.'}
 }
} finally {Pop-Location}
