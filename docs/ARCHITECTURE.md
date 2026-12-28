# Architecture

Pixel to Structure follows a strictly offline-first, in-memory pipeline with zero external Go module dependencies.

```
SCREEN CAPTURE (internal/capture)
    |
    v  in-memory *image.NRGBA (no temp files)
IMAGE PREPROCESSING (internal/ocr/preprocess.go)
    |
    v  optional grayscale / denoise / contrast / smart upscale
OCR ENGINE (internal/ocr/winocr_windows.go -> Windows.Media.Ocr via combase.dll)
    |
    v  immutable models.OCRResult (lines, words, bounding boxes in original coords)
LAYOUT ANALYSIS (internal/layout/)
    |  - wide-gap segment splitting
    |  - column gutter detection & reading order
    |  - borderless table clustering
    |  - headings, paragraphs, lists, code/terminal blocks
    v
SEMANTIC CLASSIFICATION (internal/classifier/)
    |  - warnings, errors, stack traces, links
    |  - file paths, URLs, developer-mode language hints
    v
OPTIONAL AI ENHANCEMENT (internal/ai/)
    |  - skipped unless enabled; external endpoints require AllowExternal=true
    |  - stores output separately in Document.Enhanced
    v
STRUCTURED DOCUMENT (pkg/models.Document)
    |
    +---> Markdown Exporter (internal/export/markdown.go)
    +---> JSON Exporter     (internal/export/json.go)
    +---> Windows Clipboard (internal/clipboard/clipboard_windows.go)
    +---> Result Window     (internal/app/resultwindow_windows.go)
```

## Key Interfaces (`internal/document/interfaces.go`)

- `CaptureProvider`: captures screen regions into memory.
- `OCREngine`: replaceable OCR backend (currently pure-Go WinRT `Windows.Media.Ocr`).
- `LayoutProcessor`: transforms raw OCR output into a structured `models.Document`.
- `ElementClassifier`: refines element types and adds semantic metadata without altering `RawOCR`.
- `AIProvider`: optional post-processor producing a separate `models.EnhancedDocument`.
- `DocumentExporter`: serializes `models.Document` into Markdown or JSON.
- `ClipboardService`: writes formatted output to the OS clipboard.

## Package Structure

- `cmd/pixel/`: entry point supporting tray mode and headless `-input` CLI mode.
- `internal/app/`: config, slog logger, application service controller, Win32 system tray, and Win32 result preview window.
- `internal/capture/`: DPI awareness, virtual screen bounds, Win32 GDI `BitBlt` capture, fullscreen selection overlay, hotkey parser & listener.
- `internal/ocr/`: image preprocessing, coordinate rescaling, normalization, and pure-Go `Windows.Media.Ocr` WinRT bridge.
- `internal/layout/`: segment splitting, multi-column reading order, table reconstruction, block grouping.
- `internal/classifier/`: deterministic semantic rules and developer-mode language heuristics.
- `internal/document/`: pipeline orchestrator, deep cloning, interfaces.
- `internal/ai/`: `NoOpProvider` and `OpenAICompatProvider` (local & external with consent gate).
- `internal/export/`: Markdown exporter, JSON exporter, atomic file writer.
- `internal/clipboard/`: Win32 Unicode clipboard writer.
- `pkg/models/`: stable hierarchical schema (`BoundingBox`, `Element`, `TableData`, `OCRResult`, `EnhancedDocument`, `Document`).
- `tests/`: fixture dataset (`tests/fixtures/`) and end-to-end Windows OCR integration tests.
- `scripts/`: fixture generator and build scripts.
- `installer/`: Inno Setup 6 installer script.

## Design Invariants

1. **No disk screenshots by default**: `Win32Capture` holds pixels solely in Go slices/DIB sections.
2. **Immutable raw OCR**: `Document.RawOCR` is deep-cloned before classification or AI enhancement.
3. **Consent-gated AI**: External endpoints are skipped unless `AllowExternal` is explicitly true; screenshot pixels are never transmitted.
4. **Honest confidence**: `Windows.Media.Ocr` does not provide numeric confidence scores, so `0` is recorded instead of fabricating values.
5. **Non-blocking UI**: Captures and OCR run in worker goroutines so the tray message loop stays responsive.
