# Pluggable OCR Engine Architecture

Pixel → Structure decouples screenshot capture, layout intelligence, and document export from OCR inference via the unified `ManagedEngine` interface (`internal/ocr/types.go`). Every engine produces the same `models.OCRResult` with coordinates normalized back to the **original captured screenshot**.

## Available & Planned Engines

| Engine | ID | Status | Disk Storage (Models) | Runtime RAM Budget | CPU / GPU | Confidence Reported? |
| --- | --- | --- | --- | --- | --- | --- |
| **Windows OCR** (`Windows.Media.Ocr`) | `windows_ocr` | Built-in fallback | **0 MB** (built into Windows 10/11) | ~20–60 MB | Native CPU | No (`N/A`) |
| **PaddleOCR (PP-OCRv5)** | `paddle_ocr` | Default (Server) | ~30–180 MB (Mobile) / ~250–450 MB (Server) | ~1.5–2.5 GB planning budget (Mobile CPU) | CPU or DirectML | Yes (`0.0–1.0`) |
| **Tesseract OCR** | `tesseract` | Optional CLI/TSV adapter | ~30–60 MB binary + ~1–4 MB/lang pack | ~80–250 MB | CPU | Yes (`0.0–1.0`) |
| **EasyOCR** | `easy_ocr` | Adapter not yet available | ~800 MB–2.5 GB (with PyTorch) | ~2.0–4.0 GB | CPU or DirectML | Yes |
| **docTR** | `doctr` | Adapter not yet available | ~600 MB–1.8 GB | ~1.8–3.5 GB | CPU or DirectML | Yes |

> **Important:** Model **disk storage** is strictly separate from **runtime RAM**. Models are never downloaded automatically at startup, and only one heavy engine is kept loaded in memory at a time.

## Strengths & Trade-offs

- **Windows OCR**: Fastest startup, zero disk overhead, works out of the box on Windows 10/11. Does not expose word-level confidence scores and can drop tiny isolated punctuation or thin monospace glyphs.
- **PaddleOCR (PP-OCRv5 Mobile / Server)**: Strong recognition on dense UI screenshots, small fonts, tables, and mixed languages. Uses a local stdin/stdout JSON sidecar (zero exposed network port). Dependencies are installed into an app-managed venv based on an existing Python, unless all compatible packages already exist in the selected Python. The managed installer provides CPU inference with optional DirectML acceleration.
- **Tesseract OCR**: Lightweight open-source CPU engine with word-level bounding boxes, confidence scores, and individually downloadable `.traineddata` language packs (`eng`, `deu`, `fra`, `spa`, `rus`, `chi_sim`, `jpn`). Streams PNG over stdin → parses TSV stdout with zero temporary files.
- **EasyOCR / docTR**: Optional CPU PyTorch dependencies can be installed into an app-managed venv after confirmation. Their inference adapters and model activation are not yet available.

## Model Profiles

| Profile | Intended Use | PaddleOCR Mapping |
| --- | --- | --- |
| `lightweight` | Fastest interactive captures, lowest memory | PP-OCRv5 Mobile |
| `balanced` | Recommended everyday desktop usage | PP-OCRv5 Mobile + preprocessing |
| `accuracy` | Dense documents, archival accuracy | PP-OCRv5 Server |

## Installing OCR Engines

### Tesseract OCR
1. If no installation is detected, use **Get Standalone Installer** in the Tesseract card to visit the Windows installer page. Pixel → Structure does not install Python or Tesseract automatically.
2. In Pixel → Structure, open **OCR Engines → Tesseract OCR** and download the desired language pack (`eng`, `deu`, `fra`, `spa`, `rus`, `chi_sim`, `jpn`). Files are stored inside `%LOCALAPPDATA%\PixelToStructure\ocr-engines\tesseract\tessdata\`.

### PaddleOCR Sidecar (PP-OCRv5)
1. Open **OCR Engines**. The app checks for 64-bit Python 3.10-3.12 at startup. If missing, install it once. Windows OCR works without Python.
2. Click **Download** on Mobile or Server. The app saves the model, prepares dependencies as needed, extracts the files and tests recognition. **Advanced setup** lets you select a different interpreter or manage dependencies manually.
3. PP-OCRv5 Server is the default for new installs. Windows OCR handles captures until the preferred model finishes setup and activates automatically. For other models, click **Apply** to change the default for future captures. If setup was interrupted, use **Retry** or **Finish setup** to reuse downloaded files.

### GPU acceleration on Windows

Select **Prefer GPU (DirectML)** in OCR Engines and click **Apply settings** with PaddleOCR active. First setup adds ONNX Runtime DirectML and a separate converter to the managed runtime (about 140 MB of downloads). The app converts the installed detector and recognizer locally and stores the ONNX files beside the weights. First use can take several minutes.

**Auto** uses installed DirectML components on a hardware DirectX 12 adapter, preferring the most dedicated video memory. **CPU Only** skips DirectML. The active backend badge reports the loaded device. GPU errors during initialization or prediction fall back to CPU. PaddleX still handles image preparation and text decoding. The integration targets PaddleX 3.1.0. Test the predictor interface when upgrading PaddleX.

### EasyOCR and docTR dependencies
Use **Check Requirements** on either engine card. The dialog lists pinned CPU PyTorch/toolkit packages, approximate download and disk use, model storage, and RAM budget. Installation requires a previously selected compatible Python and explicit confirmation. Packages go into a per-engine app-managed venv, unless all compatible packages already exist in the selected Python and can be reused. These engines cannot yet be applied or tested because their inference adapters are not implemented.

## One-Click Downloads & Model Management

Every OCR engine card in **OCR Engines** displays a contextual action button:
- **Download** — model/language pack is not installed.
- **Downloading…** — shows percentage, downloaded vs total MB, live speed (`MB/s`), estimated time remaining (`ETA`), and a **Cancel** button (retains `.part` file for resume).
- **Installing…** — verifying SHA-256 checksums and persisting model metadata. PaddleOCR prepares missing packages during setup.
- **Ready / Installed** — verified and ready (shows **Set as Default** when not active).
- **Update** — a newer compatible model version is available in the catalog.
- **Retry** — previous download/verification failed.

All downloads are stored under `%LOCALAPPDATA%\PixelToStructure\ocr-engines\` with state persisted in `manifest.json`. The **Model Management** section displays total real disk space used, individual model sizes, version/update badges, alternative model profiles (`PP-OCRv5 Mobile`, `PP-OCRv5 Server`, Tesseract language packs), and per-model **Remove** buttons.

## How Runtime Engine Switching Works

1. `ocr.Manager.Switch` instantiates the requested engine via `ocr.Registry`.
2. It runs `Health(ctx)` before activating the engine.
3. If the health check fails, the **previously working engine remains active**, and an explicit error is returned so the UI can inform the user (never silently falling back).
4. If healthy, the previous loaded engine is closed via `Close()` to release RAM/sidecar processes cleanly.
5. Preferences are persisted to `config.json` under `"ocr"`.

## Comparing & Benchmarking Engines

Open **OCR Engines → Benchmark & Compare Engines** after capturing a region. Selected engines run **sequentially** (to prevent simultaneous heavy model RAM spikes) and report:
- Extracted text & line-level bounding-box SVG overlay on the original screenshot
- Processing duration (`ms`), word count, line count, and Go heap allocation delta (`KB`)
- Average confidence (marked `N/A` when not reported; engine-specific confidence scores are **not** directly comparable accuracy percentages across different engines)

## How to Add Another OCR Engine

1. Implement `ocr.ManagedEngine` (`ID`, `Name`, `Version`, `Descriptor`, `Health`, `Recognize`, `Close`) in a new file `internal/ocr/adapter_<name>.go`.
2. Normalize bounding boxes back to original screenshot dimensions using `RescaleOCRResult` and `ensureResultBBox`.
3. Set `ConfidenceReported: true` only if the engine genuinely outputs numeric confidence scores (clamped to `[0, 1]`).
4. Register your factory and descriptor function in `DefaultRegistry()` inside `internal/ocr/registry.go`.
5. No changes are required in `internal/layout/`, `internal/classifier/`, `internal/export/`, `internal/mcp/`, or the UI pages.
