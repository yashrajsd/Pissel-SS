# Generates deterministic PNG test fixtures for Pixel to Structure using System.Drawing.
param(
    [string]$OutDir = "tests/fixtures"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

Add-Type -AssemblyName System.Drawing
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

function New-Canvas([int]$W, [int]$H, [string]$Bg = "#FFFFFF") {
    $bmp = New-Object System.Drawing.Bitmap($W, $H)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit
    $g.Clear([System.Drawing.ColorTranslator]::FromHtml($Bg))
    return @{ Bmp = $bmp; G = $g }
}

function Save-Canvas($Canvas, [string]$Name) {
    $path = Join-Path $OutDir $Name
    $Canvas.Bmp.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
    $Canvas.G.Dispose()
    $Canvas.Bmp.Dispose()
    Write-Host "Generated $path"
}

$black = [System.Drawing.Brushes]::Black
$dark  = New-Object System.Drawing.SolidBrush([System.Drawing.ColorTranslator]::FromHtml("#1F2937"))
$red   = New-Object System.Drawing.SolidBrush([System.Drawing.ColorTranslator]::FromHtml("#B91C1C"))
$white = [System.Drawing.Brushes]::White
$cyan  = New-Object System.Drawing.SolidBrush([System.Drawing.ColorTranslator]::FromHtml("#38BDF8"))
$gray  = New-Object System.Drawing.SolidBrush([System.Drawing.ColorTranslator]::FromHtml("#4B5563"))

$h1Font   = New-Object System.Drawing.Font("Segoe UI", 24, [System.Drawing.FontStyle]::Bold)
$h2Font   = New-Object System.Drawing.Font("Segoe UI", 16, [System.Drawing.FontStyle]::Bold)
$bodyFont = New-Object System.Drawing.Font("Segoe UI", 12, [System.Drawing.FontStyle]::Regular)
$monoFont = New-Object System.Drawing.Font("Consolas", 12, [System.Drawing.FontStyle]::Regular)

# 1. Documentation
$c = New-Canvas 820 340
$c.G.DrawString("Getting Started Guide", $h1Font, $black, 28, 22)
$c.G.DrawString("Pixel to Structure extracts structured Markdown and JSON", $bodyFont, $dark, 28, 80)
$c.G.DrawString("from any selected Windows screen region completely offline.", $bodyFont, $dark, 28, 104)
$c.G.DrawString("Key Features", $h2Font, $black, 28, 152)
$c.G.DrawString("- Global shortcut region selection", $bodyFont, $dark, 36, 192)
$c.G.DrawString("- Local Windows OCR with bounding boxes", $bodyFont, $dark, 36, 218)
$c.G.DrawString("- Borderless table reconstruction", $bodyFont, $dark, 36, 244)
$c.G.DrawString("https://example.com/docs/pixel-to-structure", $bodyFont, $gray, 28, 290)
Save-Canvas $c "documentation.png"

# 2. Two-column webpage
$c = New-Canvas 860 280
$c.G.DrawString("Release Highlights", $h1Font, $black, 28, 20)
$c.G.DrawString("Column one describes the offline OCR", $bodyFont, $dark, 28, 86)
$c.G.DrawString("pipeline running directly in memory", $bodyFont, $dark, 28, 110)
$c.G.DrawString("without writing temporary images.", $bodyFont, $dark, 28, 134)
$c.G.DrawString("Privacy comes first by default.", $bodyFont, $dark, 28, 158)

$c.G.DrawString("Column two covers structured export", $bodyFont, $dark, 470, 86)
$c.G.DrawString("supporting Markdown, JSON schemas,", $bodyFont, $dark, 470, 110)
$c.G.DrawString("developer mode language hints, and", $bodyFont, $dark, 470, 134)
$c.G.DrawString("optional local AI enhancement.", $bodyFont, $dark, 470, 158)
Save-Canvas $c "two_column.png"

# 3. Programming code (Go)
$c = New-Canvas 760 260 "#F8FAFC"
$c.G.DrawString("package main", $monoFont, $dark, 28, 28)
$c.G.DrawString('import "fmt"', $monoFont, $dark, 28, 56)
$c.G.DrawString("func add(a, b int) int {", $monoFont, $dark, 28, 92)
$c.G.DrawString("return a + b", $monoFont, $dark, 68, 120)
$c.G.DrawString("}", $monoFont, $dark, 28, 148)
$c.G.DrawString("func main() {", $monoFont, $dark, 28, 184)
$c.G.DrawString('fmt.Println(add(2, 3))', $monoFont, $dark, 68, 212)
Save-Canvas $c "code_go.png"

# 4. Terminal output
$c = New-Canvas 780 220 "#111827"
$c.G.DrawString("PS C:\src\pixel> go test ./...", $monoFont, $cyan, 24, 28)
$c.G.DrawString("ok  github.com/yashrajsd/pissel/internal/layout  0.04s", $monoFont, $white, 24, 62)
$c.G.DrawString("ok  github.com/yashrajsd/pissel/internal/export  0.02s", $monoFont, $white, 24, 92)
$c.G.DrawString("PS C:\src\pixel> go build ./cmd/pixel", $monoFont, $cyan, 24, 132)
$c.G.DrawString("Build succeeded in 1.2s", $monoFont, $white, 24, 166)
Save-Canvas $c "terminal.png"

# 5. Borderless table
$c = New-Canvas 760 220
$c.G.DrawString("Service", $h2Font, $black, 28, 28)
$c.G.DrawString("Port", $h2Font, $black, 260, 28)
$c.G.DrawString("Latency", $h2Font, $black, 480, 28)

$c.G.DrawString("Gateway", $bodyFont, $dark, 28, 72)
$c.G.DrawString("8080", $bodyFont, $dark, 260, 72)
$c.G.DrawString("12ms", $bodyFont, $dark, 480, 72)

$c.G.DrawString("Indexer", $bodyFont, $dark, 28, 110)
$c.G.DrawString("9090", $bodyFont, $dark, 260, 110)
$c.G.DrawString("28ms", $bodyFont, $dark, 480, 110)

$c.G.DrawString("Worker", $bodyFont, $dark, 28, 148)
$c.G.DrawString("7070", $bodyFont, $dark, 260, 148)
$c.G.DrawString("41ms", $bodyFont, $dark, 480, 148)
Save-Canvas $c "table.png"

# 6. Error message
$c = New-Canvas 780 180 "#FEF2F2"
$c.G.DrawString("ERROR: connection refused to database server", $h2Font, $red, 28, 30)
$c.G.DrawString("at C:\app\internal\db\pool.go line 84", $monoFont, $dark, 28, 78)
$c.G.DrawString("Retry limit exceeded after 5 attempts.", $bodyFont, $dark, 28, 116)
Save-Canvas $c "error_message.png"

# 7. Mixed content
$c = New-Canvas 820 380
$c.G.DrawString("Deployment Checklist", $h1Font, $black, 28, 22)
$c.G.DrawString("Verify all services are healthy before releasing.", $bodyFont, $dark, 28, 78)
$c.G.DrawString("WARNING: backup production state first.", $bodyFont, $red, 28, 120)
$c.G.DrawString("1. Run unit tests", $bodyFont, $dark, 28, 166)
$c.G.DrawString("2. Build Windows binary", $bodyFont, $dark, 28, 194)
$c.G.DrawString("Module", $h2Font, $black, 28, 250)
$c.G.DrawString("Status", $h2Font, $black, 300, 250)
$c.G.DrawString("Capture", $bodyFont, $dark, 28, 290)
$c.G.DrawString("Ready", $bodyFont, $dark, 300, 290)
$c.G.DrawString("Exporter", $bodyFont, $dark, 28, 326)
$c.G.DrawString("Ready", $bodyFont, $dark, 300, 326)
Save-Canvas $c "mixed_content.png"
