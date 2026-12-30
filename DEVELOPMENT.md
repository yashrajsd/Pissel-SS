# Development Status

| Milestone | Status | Notes |
| --- | --- | --- |
| 1. Repository & architecture | Complete | Retained pure-Go zero-dependency backend (`CGO_ENABLED=0`), added embedded `frontend/` + `internal/ui/` launched in a dedicated Edge WebView2 app window with tray integration. |
| 2. Light-themed desktop UI & shell | Complete | Warm light-themed UI (`frontend/src/`) with Dashboard, Result Viewer, Integrations, and Settings views, micro-interactions, skeleton loading, toasts, modals, and reduced-motion accessibility support. |
| 3. Capture & offline OCR integration | Complete | Wired existing Win32 DPI-aware multi-monitor capture overlay and pure-Go `Windows.Media.Ocr` engine directly into `app.Service` with live SSE progress banners, in-memory history, and activity feed. |
| 4. Structured result viewer | Complete | Screenshot preview (in-memory PNG endpoint with `no-store`), Visual Document tree, Markdown, JSON, and Plain Text tabs; bounding boxes, confidence, copy/save actions, and Send to AI. |
| 5. Local MCP server | Complete | `internal/mcp/` Streamable HTTP MCP server (`2025-03-26`) exposing 6 scoped tools (`capture_screen`, `get_selected_region`, `extract_screen_context`, `get_last_capture`, `export_capture`, `get_capture_metadata`), localhost-only, Origin CSRF guard, explicit user approval handler, concurrency-safe, plus `-mcp-stdio` bridge adapter. |
| 6. GUI-managed MCP lifecycle | Complete | **Enable AI Integration** switch, Start/Stop/Restart buttons, live state badges (`stopped`/`starting`/`running`/`restarting`/`error`), tray menu toggle, auto-start persistence, and graceful shutdown. |
| 7. VS Code integration | Complete | Detects VS Code installations, reads `%APPDATA%\Code\User\mcp.json`, previews side-by-side safe JSON merge diff, requires confirmation, disconnects cleanly without touching unrelated keys, and performs live `initialize` + `tools/list` verification. |
| 8. Claude Code & Cursor integration | Complete | Unified `internal/integration.Manager` supporting `~/.claude.json` and `~/.cursor/mcp.json`, plus copyable HTTP and `-mcp-stdio` snippets for other MCP clients. Honest status separation (`Installed`, `Configured`, `Connected`, `Verified`). |
| 9. Testing, reliability, docs & packaging | Complete | Added unit/integration tests for `internal/mcp`, `internal/integration`, and `internal/ui` alongside existing OCR, layout (8 scenarios), classifier, AI, export, and live fixture tests; updated `README.md`, `DEVELOPMENT.md`, `docs/ARCHITECTURE.md`, and `docs/INTEGRATIONS.md`. |

## Earlier Core Milestones

- **OCR Engine**: Pure-Go `combase.dll` WinRT `Windows.Media.Ocr` (zero CGO, ~25–150 ms per region).
- **Layout Intelligence**: Word-to-line baseline grouping (mixed font sizes), multi-column negative-coordinate reading order, paragraph boundaries, borderless tables, nested lists, and nested `ElementSection` hierarchy.
- **Developer Mode**: Errors, warnings, stack traces, CLI commands, links, Windows/POSIX paths, and 9 language hints.
- **Optional AI Enhancement**: `NoOpProvider` (default) + consent-gated `OpenAICompatProvider` storing output separately in `Document.Enhanced`.

## Paragraph Grouping Rules (`internal/layout/paragraphs.go`)

All paragraph boundary checks are dimensionless (normalized to effective line height `refH` and local baseline/top-to-top pitch `normalPitch`, with zero fixed pixel floors):

1. **Effective line height (`effectiveLineHeight`)**: Uses the upper-quartile height across non-punctuation word bounding boxes (falling back to the line box height) so lines without ascenders/descenders do not skew comparisons.
2. **Vertical whitespace**: Computes both `edgeGapRatio = (next.Y - prev.Bottom) / refH` and `pitchRatio = (next.Y - prev.Y) / normalPitch` (lower median of tightly spaced line steps in the same column/region). Splits when `pitchRatio > 1.38 && edgeGapRatio > 0.65`, or `edgeGapRatio > 1.08` when no local pitch sample exists.
3. **Font-size changes (`isFontSizeChange`)**: Tolerates tight-ink OCR ascender/descender height fluctuations (e.g., `12px` no-descender vs `16px` full-height = `1.33×`). Splits on unambiguous size jumps (`ratio >= 1.48` or `<= 0.60`), or moderate jumps (`>= 1.35` / `<= 0.70`) corroborated by vertical spacing (`edgeGapRatio >= 0.70`).
4. **Indentation & alignment**: Uses `indentTol = refH * 1.15`. Allows a classic first-line indent (`line 1` right of `line 2` by up to `4.5× refH`), splits on sudden inward indents or shifts away from the established line-2 body margin, and splits when similar-width lines shift horizontal center by more than `2.5× refH`.
5. **Punctuation & non-paragraph blocks**: Sentence-ending punctuation (`.`, `!`, `?`) never independently breaks a paragraph. Headings (`ratio >= 1.42`, or `>= 1.18` with isolation), lists, code blocks, terminal blocks, tables, warnings, links, and columns remain strictly separate.
6. **Preservation**: Original `RawOCR` line-level and word-level bounding boxes and confidence values are never discarded or altered.

## Known Limitations

- `Windows.Media.Ocr` does not provide numeric per-word confidence scores; the app reports `0` / `N/A` honestly rather than fabricating confidence values.
- MCP does not directly insert text into arbitrary IDE chat boxes; **Send to AI** copies formatted context to the clipboard for immediate paste while also exposing it via `get_last_capture`.
- When running inside a non-interactive environment, live desktop window rendering, mouse dragging on the overlay, tray menu clicks, and real VS Code/Cursor/Claude reload checks must be verified manually on an interactive Windows desktop.
- Dark mode is intentionally disabled/planned; light theme is the default.

## Windows updates

Installed copies of Pissel v0.2.0 and later check the public GitHub repository for the latest stable release shortly after startup and every 12 hours. Settings lets you disable automatic checks and downloads or check manually. Updates use the full installer, so the first download can be large. Pissel verifies the GitHub asset size and SHA-256 digest during download and again before launch. Only choose Restart and update after saving any session-only work.

### Maintaining releases

Build on Windows x64 with Go, the existing voice bundle in bin/Pixel-GPU/voices and Inno Setup (ISCC on PATH or bin/setup-tools/compiler/ISCC.exe). Use a clean checkout with the current frontend bundles and Windows icon resources prepared. Keep the same installer AppId and update restart handling.

- Build and test locally with `.\scripts\release.ps1 -Version 0.2.1`.
- To publish, push the reviewed commit first. With GitHub CLI authenticated as a maintainer, run `.\scripts\release.ps1 -Version 0.2.1 -Publish`. Choose a fresh increasing version for each release.
- Alternatively, create a public stable release at that commit with the matching tag (for example v0.2.1) and attach bin/Pissel-Setup-x64.exe under its exact filename. The updater requires GitHub's SHA-256 asset digest. Keep the repository and release privileges protected since this digest comes from the same GitHub release as the binary.
