# Architecture

Pixel → Structure is a single-binary, offline-first Windows desktop application with a Go backend, embedded light-themed web UI (rendered in a frameless Microsoft Edge WebView2 app window), native Win32/WinRT capture & OCR, and a built-in localhost MCP server.

```
┌─────────────────────────────────────────────────────────────────────┐
│  Desktop Frontend (frontend/src — warm light theme, embedded)       │
│  Dashboard · Result Viewer · Integrations · Settings                │
└───────────────────────────────┬─────────────────────────────────────┘
                                │ localhost REST + SSE (per-session token)
┌───────────────────────────────▼─────────────────────────────────────┐
│  internal/ui/server.go (API, SSE events, approval broker)           │
└───────────────────────────────┬─────────────────────────────────────┘
                                │
┌───────────────────────────────▼─────────────────────────────────────┐
│  internal/app/service.go (orchestration, history, config, activity) │
├── internal/capture/       Win32 BitBlt + DPI-aware overlay + hotkey │
├── internal/ocr/           preprocessing + Windows.Media.Ocr (WinRT) │
├── internal/layout/        lines, columns, tables, section tree      │
├── internal/classifier/    deterministic + developer mode hints        │
├── internal/ai/            optional NoOp / OpenAI-compat provider    │
├── internal/export/        Markdown, JSON, atomic file save          │
├── internal/clipboard/     Win32 Unicode clipboard                   │
├── internal/settings/      Windows HKCU Run startup helper           │
├── internal/mcp/           managed localhost Streamable HTTP MCP     │
└── internal/integration/   IDE detection, safe JSON merge, probing   │
```

## Key Design Decisions

1. **Zero external Go dependencies & zero CGO**: All Win32 and WinRT integrations (`user32`, `gdi32`, `shcore`, `shell32`, `comdlg32`, `advapi32`, `combase`) use `syscall.NewLazyDLL`.
2. **Embedded UI in WebView2 app window**: No Wails CLI or Node build pipeline is required to compile the desktop app. Static ES modules + CSS under `frontend/src/` are embedded via `//go:embed` (`frontend/embed.go`) and launched with Edge `--app=` mode (falling back to default browser if Edge is absent).
3. **Managed MCP server lifecycle**: `internal/mcp.Manager` runs inside the desktop app process, binds strictly to `127.0.0.1`, stops cleanly on shutdown, and never leaves orphaned processes.
4. **Separate approval flow**: AI-initiated screenshot captures (`capture_screen`, `extract_screen_context`) block on an explicit user approval request forwarded to the UI over SSE.
5. **Safe IDE config merges**: `internal/integration.Manager` parses existing JSON, refuses to overwrite invalid JSON, previews the exact diff before writing, and removes only `pixel-to-structure` on disconnect.
6. **Immutable raw OCR**: `Document.RawOCR` is deep-cloned before classification or optional AI enhancement.
7. **Honest statuses & confidence**: `Windows.Media.Ocr` does not report per-word confidence scores (`0` / `N/A`), and integrations cleanly separate `installed`, `configured`, `connected`, and `verified`.

## Package Layout

- `cmd/pixel/`: entry point (desktop app + system tray, `-tray` minimized mode, `-input` CLI mode, `-mcp-stdio` bridge adapter).
- `frontend/`: embedded light-themed UI (`index.html`, `styles/theme.css`, `animations/motion.css`, `services/api.js`, `components/ui.js`, `pages/{dashboard,viewer,integrations,settings}.js`, `app.js`).
- `internal/app/`: config, slog logger, orchestration service, system tray, quick native result window.
- `internal/ui/`: authenticated localhost HTTP/SSE server and Windows app-window launcher.
- `internal/mcp/`: Streamable HTTP MCP server (`2025-03-26`), 6 scoped tools, and stdio bridge.
- `internal/integration/`: VS Code, Claude Code, Cursor, and generic MCP client detector/configurator/verifier.
- `internal/settings/`: Windows autostart registry helper.
- `internal/capture/`: DPI awareness, virtual screen bounds, GDI capture, dimmed selection overlay, global hotkey listener.
- `internal/ocr/`: preprocessing, normalization, pure-Go `Windows.Media.Ocr` WinRT bridge.
- `internal/layout/`: line grouping, column/reading-order partitioning, paragraph boundaries, borderless tables, section/list tree.
- `internal/classifier/`: deterministic semantic rules & 9-language developer mode hints.
- `internal/document/`: interfaces and pipeline orchestrator.
- `internal/ai/`: optional `NoOpProvider` and consent-gated `OpenAICompatProvider`.
- `internal/export/`: Markdown/JSON exporters and atomic save.
- `internal/clipboard/`: Win32 Unicode clipboard service.
- `pkg/models/`: stable hierarchical document schema (`BoundingBox`, `Element`, `TableData`, `OCRResult`, `Document`).
