# Pixel to Structure

Lightweight, offline-first Windows desktop utility that turns any selected screen region into structured **Markdown** or **JSON** — completely in memory, with zero temporary screenshot files and zero external Go dependencies.

## Features

- **System tray background app** with global shortcut (`Ctrl+Shift+X` by default).
- **Per-monitor DPI-aware selection overlay** supporting multi-monitor setups and negative virtual-screen coordinates.
- **Offline `Windows.Media.Ocr` engine** invoked directly in-process via pure-Go `combase.dll` WinRT COM calls (no CGO, no C++ compiler, no subprocesses).
- **Geometric layout engine** with reading order detection, two-column handling, headings, paragraphs, lists, code indentation, and borderless table reconstruction.
- **Developer mode** recognizing code blocks, terminal output, errors, stack traces, file paths, URLs, and language hints (`go`, `python`, `javascript`, `typescript`, `java`, `cpp`, `rust`, `bash`, `powershell`).
- **Deterministic Markdown & JSON exporters** sharing the same hierarchical document schema (`raw_ocr` preserved separately from classified/enhanced output).
- **Optional AI enhancement** (local LLM like Ollama/LM Studio or OpenAI-compatible API). External APIs are never called without explicit user consent and never receive screenshot pixels.
- **Native Win32 result preview window** with original screenshot preview, Markdown/JSON/Elements/AI Enhanced tabs, copy & save buttons, and developer/AI toggles.

## Architecture

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the full pipeline diagram, package layout, and interface contracts.

## Requirements

- Windows 10 or Windows 11 (x64) with at least one Windows OCR language pack installed (e.g. `en-US`).
- Go 1.22+ (built with Go 1.27.4, `CGO_ENABLED=0`, zero external modules).
- No C++ compiler or Windows SDK required.

## Build

```powershell
.\scripts\build.ps1
```

Or build manually:

```powershell
go build -ldflags "-H=windowsgui" -o bin\pixel.exe ./cmd/pixel
go build -o bin\pixel-cli.exe ./cmd/pixel
```

## Usage

### Tray Mode (default)

Launch `bin\pixel.exe`:

1. Press `Ctrl+Shift+X` (or click the tray icon).
2. Drag to select any region across any monitor (`Esc` or right-click cancels; mouse release or `Enter` confirms).
3. Offline OCR + layout analysis + classification run in memory.
4. Markdown (or JSON, if configured) is copied to the clipboard and a confirmation notification appears.
5. Right-click the tray icon to open the **Last Result** window, switch default format, or toggle **Developer Mode** / **AI Enhancement**.

### Headless CLI Mode

```powershell
.\bin\pixel-cli.exe -input tests\fixtures\table.png -format markdown
.\bin\pixel-cli.exe -input tests\fixtures\code_go.png -dev -format json -out out.json
```

Flags:
- `-config <path>`: path to `config.json` (defaults to `%APPDATA%\PixelToStructure\config.json`).
- `-input <file>`: process an image file headlessly instead of launching the tray.
- `-out <file>`: write output to a file instead of stdout.
- `-format markdown|json`: override default export format.
- `-dev`: enable developer mode.
- `-hotkey "Ctrl+Shift+X"`: override global shortcut.
- `-result-window`: open the preview window after each capture.
- `-copy`: copy CLI output to clipboard.
- `-version`: print version and exit.

## Configuration

Saved at `%APPDATA%\PixelToStructure\config.json`:

```json
{
  "hotkey": "Ctrl+Shift+X",
  "default_format": "markdown",
  "auto_copy": true,
  "show_result_window": false,
  "developer_mode": false,
  "ocr_language": "",
  "ai": {
    "enabled": false,
    "provider": "none",
    "endpoint": "",
    "model": "",
    "api_key_env": "",
    "allow_external": false,
    "timeout_seconds": 30,
    "fix_ocr_errors": true,
    "improve_tables": true,
    "detect_languages": true
  },
  "log_level": "info",
  "notify_on_copy": true,
  "save_screenshots": false
}
```

## Testing

```powershell
.\scripts\generate_fixtures.ps1
go test -v -bench=. ./...
```

### Native UI Verification Procedure (Windows)

Automated tests exercise live `Windows.Media.Ocr` on generated PNG fixtures. To manually verify interactive desktop hooks:
1. Run `bin\pixel.exe` and confirm the blue grid tray icon appears with startup notification.
2. Press `Ctrl+Shift+X`, verify the dimmed fullscreen overlay covers all monitors (including monitors left/above primary with negative coordinates).
3. Press `Esc` and confirm capture cancels cleanly with no temp files created.
4. Press `Ctrl+Shift+X`, drag a region containing a table or code, release mouse, paste (`Ctrl+V`) into an editor, and confirm structured Markdown matches the selected region.
5. Double-click the tray icon to inspect the Result Preview window (screenshot preview, Markdown, JSON, Elements, Copy/Save buttons, Dev Mode toggle).
6. Right-click the tray icon -> **Exit** and verify the icon disappears and `Ctrl+Shift+X` is unregistered.

## Installer

Compile [installer/pixel-to-structure.iss](installer/pixel-to-structure.iss) with Inno Setup 6 (`iscc installer\pixel-to-structure.iss`) after running `.\scripts\build.ps1`.

## Limitations

- `Windows.Media.Ocr` does not report numeric per-word confidence scores; the app reports `0` / `N/A` rather than fabricating confidence numbers.
- Screenshot code recovery is best-effort; small or low-contrast fonts may introduce OCR character errors (use preprocessing or optional local AI review to compare).
- Global hotkey registration may fail if another running application already owns the same shortcut.
