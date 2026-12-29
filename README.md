# Pixel → Structure

A lightweight, offline-first Windows desktop application that transforms any screen region into structured **Markdown** or **JSON** — and bridges that visual context directly to your AI coding assistants via a built-in localhost **MCP server**.

Zero external Go dependencies. Zero CGO. Zero temp screenshot files by default.

## Key Features

- **Modern Light-Themed Desktop UI**: Warm off-white workspace inspired by Linear, Raycast, and modern Windows 11 apps, featuring subtle micro-interactions, skeleton loading, toast notifications, and full OS reduced-motion accessibility support.
- **System Tray + Global Shortcut**: Runs quietly in the background (`Ctrl+Shift+X` by default).
- **Per-Monitor DPI-Aware Capture Overlay**: Multi-monitor support including negative virtual-screen coordinates (`Esc`/right-click to cancel, release/`Enter` to confirm).
- **Offline `Windows.Media.Ocr` Engine**: Pure-Go `combase.dll` WinRT bridge running in memory with optional preprocessing (auto-upscale, grayscale, contrast, 3×3 median denoise).
- **Layout Intelligence & Section Tree**: Word-to-line baseline grouping (mixed font sizes), multi-column reading order (2/3+ columns), paragraph boundary detection, borderless table reconstruction, nested lists, and nested `ElementSection` hierarchy.
- **Developer Mode**: Recognizes code blocks, terminal output, errors, stack traces, URLs, Windows/POSIX file paths, and 9 language hints (`go`, `python`, `javascript`, `typescript`, `java`, `cpp`, `rust`, `bash`, `powershell`).
- **Structured Result Viewer**: Inspect original screenshot preview alongside **Visual Document**, **Markdown**, **JSON**, and **Plain Text** views with bounding boxes, confidence, copy/save actions, and **Copy context**. Pick a format or search open Windows app windows in **Destination**. **Copy & switch** copies the selected capture as AI-ready Markdown and requests focus for the chosen window. Paste manually with Ctrl+V. No messages are submitted automatically.
- **Built-in Localhost MCP Server**: Managed directly from the **Integrations** page (`Enable AI Integration` toggle, Start/Stop/Restart controls, live status, 6 scoped tools, explicit user approval modal before any AI-initiated capture).
- **Safe IDE Integration Setup**: Detects **VS Code / GitHub Copilot**, **Claude Code**, and **Cursor**; previews exact JSON merge diffs before writing; never overwrites unrelated configs; honestly separates `Installed`, `Configured`, `Connected`, and `Verified` states.
- **Optional AI Post-Processing**: Supports local LLMs (Ollama / LM Studio) or OpenAI-compatible APIs. Off by default; external endpoints require explicit consent; this step sends text only.
- **Debug mode** uses your enabled Screen Explain vision model. Press **Ctrl+Alt+Shift+D**, click **Debug error** in Capture or use the tray to select the error and relevant stack frames. Releasing the mouse sends the selected pixels to your provider. Exclude secrets before selecting. The card shows a likely cause, suggested fix and verification steps. Select **Choose session** on the diagnosis card, then **Send prompt** or **Copy prompt**. Press **Tab** to preview the prompt. For an existing screenshot, use **Results > Debug capture > Fix prompt** to edit it.
- **Send prompt** submits the reviewed text to the visible chat in your selected Cursor, Codex, VS Code (Copilot) or Antigravity window. Open the intended conversation, choose its window once and click **Send prompt**. Pixel remembers the window until exit or a destination change. Check which conversation and agent are active before sending, since the agent may immediately edit files. Pixel uses Windows accessibility controls and requires one recognizable, empty chat input and a matching Send button. If your version does not expose these, use **Copy prompt**. Pixel brings the chosen window forward and waits for the input to clear after pressing Send. This does not confirm a server response. If submission is uncertain, check the chat before retrying.
- **Screen Explain** is a separate opt-in action. On first open, choose **Yes, set it up** to jump to its settings or **Not now** to skip the introduction. In Settings select OpenAI, Gemini, OpenRouter or local Ollama, paste your API key and choose from the automatically retrieved vision models. Ollama checks installed models without a key. Use **Test connection** to check a small generated image before enabling and saving. A cloud test may incur a charge. OpenAI and Gemini candidates are filtered by model family, so test your selection to confirm image support. Windows Credential Manager stores one key per cloud provider. Press **Ctrl+Shift+Q** or use **Explain selection** in the tray. Releasing the mouse sends the selected pixels directly to that provider, which may charge for usage. Avoid sensitive content. Escape cancels selection or closes the answer card. This action skips OCR and capture history. Copy is manual.

## Documentation

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — system architecture, invariants, and package layout.
- [docs/INTEGRATIONS.md](docs/INTEGRATIONS.md) — MCP server tools, VS Code/Claude Code/Cursor setup, stdio bridge, and security model.
- [DEVELOPMENT.md](DEVELOPMENT.md) — milestone status, verification notes, and known limitations.

## Build (Windows 10/11 x64)

Requirements: Go 1.22+ (verified on Go 1.27.4) and Windows 10/11 with an OCR language pack (e.g. `en-US`). No C++ compiler or Node build step is required.

```powershell
.\scripts\build.ps1
```

Manual build:

```powershell
go build -trimpath -ldflags "-s -w -H=windowsgui" -o bin\pixel.exe ./cmd/pixel
go build -trimpath -ldflags "-s -w" -o bin\pixel-cli.exe ./cmd/pixel
```

## Usage

### Desktop Mode (default)

Launch `bin\pixel.exe`:
- Opens the light-themed desktop dashboard and starts the Windows system tray icon.
- Press `Ctrl+Shift+X` or click **Capture Region** to select any screen area.
- Open **Integrations** to enable the local MCP server and connect VS Code, Claude Code, or Cursor without terminal commands.

### CLI & Bridge Flags

- `-tray`: start minimized in the system tray without opening the main window.
- `-input <file>`: process an image file headlessly instead of launching the desktop app.
- `-out <file>`: write output to a file when using `-input`.
- `-format markdown|json`: override default export format.
- `-dev`: enable developer mode.
- `-hotkey "Ctrl+Shift+X"`: override global shortcut.
- `-copy`: copy CLI output to clipboard.
- `-mcp-stdio`: run the stdio-to-localhost MCP bridge adapter for stdio-only clients.
- `-mcp-endpoint <url>`: override target endpoint for `-mcp-stdio`.
- `-config <path>`: path to `config.json` (defaults to `%APPDATA%\PixelToStructure\config.json`).
- `-version`: print version and exit.

## Testing

```powershell
.\scripts\generate_fixtures.ps1
go vet ./...
go test -v ./...
```

## Privacy & Security

- Screenshots are processed **in memory** and are never written to disk unless you click Save or pass `-out`.
- The embedded desktop UI server requires a per-session random authentication token and rejects non-localhost origins.
- The embedded MCP server binds strictly to `127.0.0.1`, exposes no shell or arbitrary filesystem tools, and requires explicit GUI approval before fulfilling any AI-initiated screenshot capture.

## Installer

Compile [installer/pixel-to-structure.iss](installer/pixel-to-structure.iss) with Inno Setup 6 (`iscc installer\pixel-to-structure.iss`) after running `.\scripts\build.ps1`.
