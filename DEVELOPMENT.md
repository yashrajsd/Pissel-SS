# Development Status

| Milestone | Status | Notes |
| --- | --- | --- |
| 1. Application foundation | Complete | Extended `pkg/models/document.go` (preserving existing fields), interfaces & pipeline in `internal/document/`, config & slog logger in `internal/app/`. |
| 2. Windows screen capture | Complete | Per-monitor DPI v2, negative virtual-screen coords, in-memory GDI `BitBlt` snapshot, double-buffered dimmed selection overlay (`Escape`/right-click cancel, `Enter`/release confirm), global hotkey parser & Win32 listener. |
| 3. Image preprocessing & offline OCR | Complete | Pure-Go preprocessing (auto-upscale for small crops, grayscale, contrast, 3×3 median denoise, bbox rescaling). Live pure-Go `combase.dll` WinRT `Windows.Media.Ocr` engine verified end-to-end (~100 ms, zero CGO, zero temp files). |
| 4. Geometric layout analysis | Complete | Wide-gap line segmentation, two-column gutter detection & reading order, heading detection, paragraph grouping, list grouping, code indentation estimation, terminal prompt grouping. |
| 5. Markdown & JSON export | Complete | Shared hierarchical schema, GFM Markdown (headings, paragraphs, fenced code/terminal, lists, tables, GitHub-style alerts, links), JSON with `raw_ocr` and `enhanced`, atomic file save, native Win32 Unicode clipboard. |
| 6. Table reconstruction | Complete | Borderless/bordered table X-interval clustering, header heuristic, conservative fill-ratio check (preserves original lines when uncertain). |
| 7. Developer mode | Complete | Semantic classifier for errors, warnings, stack traces, CLI commands, URLs, Windows/POSIX file paths, and 9 language hints (Go, Python, JS, TS, Java, C++, Rust, Bash, PowerShell). |
| 8. Optional AI enhancement | Complete | `NoOpProvider` (default) + `OpenAICompatProvider` supporting local LLMs and external APIs. Enforces `AllowExternal` consent, never sends screenshot pixels, keeps `RawOCR` and original elements untouched. |
| 9. Windows UI & system tray | Complete | Native Win32 `Shell_NotifyIconW` tray icon with programmatic icon, global hotkey, context menu, balloon notifications, and native Win32 Result Preview window with preview image, tabs, Copy/Save dialogs, and toggles. |
| 10. Tests, fixtures, benchmarks, installer | Complete | Unit tests, live Windows OCR tests, 7 PNG fixture scenarios + end-to-end pipeline test, layout/export benchmarks, `scripts/build.ps1`, Inno Setup script, `README.md`, `docs/ARCHITECTURE.md`, and `samples/`. |

## Environment Verification Notes

- Verified live on Windows amd64 with Go 1.27.4 (`CGO_ENABLED=0`).
- No C++ compiler or Windows 10 SDK kit was required because `Windows.Media.Ocr` is called directly through `combase.dll` WinRT COM vtables.
- Interactive desktop overlay clicks, tray menu rendering, and multi-monitor negative coordinate drags cannot be driven headlessly inside a non-interactive test session; see the manual Windows verification checklist in `README.md`.
