# Pissel

A lightweight, offline-first Windows desktop application that transforms any screen region into structured **Markdown** or **JSON** — and bridges that visual context directly to your AI coding assistants via a built-in localhost **MCP server**.

Zero external Go dependencies. Zero CGO. Zero temp screenshot files by default.

## Key Features

- **GPU acceleration for speech** is optional and off by default. In the Windows x64 GPU edition, choose **Enable GPU** on Capture or use **Settings > Read aloud** and save. English Kokoro voices use DirectML on compatible DirectX 12 devices. Initial warm-up can take several seconds. If GPU synthesis fails, Pissel retries the passage on CPU. Windows voices and OCR settings are unaffected. For local builds, copy the complete `voices` folder from the portable GPU edition beside Pixel.exe.
- **Read aloud** uses Kokoro Bella for English in the Windows x64 neural edition. Keep the bundled voices folder beside the executable. For an existing Windows voice preference, select Automatic or a Kokoro voice and save. The app uses installed Windows voices for other translation languages and when the pack is absent. Choose a voice in **Settings > Read aloud**, preview it, then save. Use **Listen** in Screen Explain, Smart Screen Translator, Debug, Results and the capture preview. In Notebooks, choose **Listen to notebook** for the complete book in reading order or **… > Listen** on one entry. Starting another reading replaces the current one. Translations prefer a matching installed language when available. Add missing voices in Windows speech settings. Speech reads notebook bodies on demand and keeps audio in memory. Kokoro processes up to 78 characters initially, then up to 145, preparing just one passage ahead. Windows voices use up to 280 characters.
- **Appearance** defaults to charcoal dark mode. Choose **Settings > Appearance > Light** or **Dark** to preview the theme, then click **Save Changes** to keep it. Notebook PDFs retain a white background.
- **System Tray + Global Shortcut**: Runs quietly in the background (`Ctrl+Shift+X` by default).
- **Per-Monitor DPI-Aware Capture Overlay**: Multi-monitor support including negative virtual-screen coordinates (`Esc`/right-click to cancel, release/`Enter` to confirm).
- **Offline `Windows.Media.Ocr` Engine**: Pure-Go `combase.dll` WinRT bridge running in memory with optional preprocessing (auto-upscale, grayscale, contrast, 3×3 median denoise).
- **Layout Intelligence & Section Tree**: Word-to-line baseline grouping (mixed font sizes), multi-column reading order (2/3+ columns), paragraph boundary detection, borderless table reconstruction, nested lists, and nested `ElementSection` hierarchy.
- **Developer Mode**: Recognizes code blocks, terminal output, errors, stack traces, URLs, Windows/POSIX file paths, and 9 language hints (`go`, `python`, `javascript`, `typescript`, `java`, `cpp`, `rust`, `bash`, `powershell`).
- **Structured Result Viewer**: Inspect original screenshot preview alongside **Visual Document**, **Markdown**, **JSON**, and **Plain Text** views with bounding boxes, confidence, copy/save actions, and **Copy context**. Pick a format or search open Windows app windows in **Destination**. **Copy & switch** copies the selected capture as AI-ready Markdown and requests focus for the chosen window. Paste manually with Ctrl+V. No messages are submitted automatically.
- **Built-in Localhost MCP Server**: Managed directly from the **Integrations** page (`Enable AI Integration` toggle, Start/Stop/Restart controls, live status, 6 scoped tools, explicit user approval modal before any AI-initiated capture).
- **Safe IDE Integration Setup**: Detects **VS Code / GitHub Copilot**, **Claude Code**, and **Cursor**; previews exact JSON merge diffs before writing; never overwrites unrelated configs; honestly separates `Installed`, `Configured`, `Connected`, and `Verified` states.
- **Optional AI Post-Processing**: Supports local LLMs (Ollama / LM Studio) or OpenAI-compatible APIs. Off by default; external endpoints require explicit consent; this step sends text only.
- **Global shortcuts** in Settings lets you change Capture region, Screen Explain, Pissel Guide, Debug error, Smart Screen Translator and Add study note. Click **Record**, press a combination and select **Save Changes**. Press Esc to cancel recording. You can also type a combination, which is useful when swapping two already registered shortcuts. **Restore defaults** resets the form. Changes take effect on save. AI shortcuts open setup when Screen Explain is off. If another app holds a shortcut at startup, Pissel retries every three seconds. The shortcuts shown below are defaults.
- **Character customization** in Settings lets you choose Jelly’s color, eyes and head, preview reactions or hide the companion. Guide and Screen Explain can use the same model response to select an expression and accessory. Debug, translation and the notebook picker have their own accessories. Reduced motion disables floating and blinking.
- **Pissel Guide** gives one step at a time. Enable Screen Explain with a vision model, focus the app and press **Ctrl+Shift+Space**. Enter a goal and choose **Send & start**. Check the suggested control, perform the action yourself and choose **Send next view**. Each send shares the visible screen within the original window bounds (including overlapping content), your goal and up to four recent suggestions with your selected provider. Hide private information first. Guide keeps suggestions in memory for this session and does not add images to Screen Memory. Back and Forward review instructions without sending. Drag the title to move Guide or close it with ×.
- **Smart Screen Translator** uses the model enabled in Screen Explain. Press **Ctrl+Alt+T**, choose **Translate** on Capture or use the tray menu, then select a region. Set the target language in **Settings > Smart Screen Translator** (English by default). The model detects the source language. **OCR + AI** sends only reviewed text and uses local OCR positions. Keep one line per original row for alignment. **AI** sends the selection and uses model-estimated positions. Press **Tab** to compare the overlay with the original, **Copy** for the full translation or **Esc** to close. For tight spacing or missing coordinates, use the full text in the panel. The overlay stays at the selected screen coordinates and does not track scrolling.
- **Capture input** applies to **Ctrl+Alt+T**, **Ctrl+Shift+Q**, **Ctrl+Shift+A** and **Ctrl+Alt+Shift+D**. After selecting a region, choose **OCR + AI** to review and edit locally recognized text, then use **Send text** or **Ctrl+Enter** to send just that text, or **AI** to send the selected image. Press Esc to cancel. In **Settings > Screen Explain > AI capture input**, choose either mode permanently or keep **Both** to ask every time. OCR errors never trigger an image upload. Escape closes the preview without sending.
- **Note style** in the sidebar sets the default for new notes in every notebook, including shortcut captures. Summarizer keeps the main takeaways. Learning adds key points, recall questions and an answer key. Developer highlights implementation, pitfalls and verification. Learning and Developer may use tables, ASCII diagrams and simple Mermaid flowcharts. Unsupported Mermaid syntax displays as code. This setting is independent of Developer mode for OCR.
- **Continuous reading** keeps the oldest entry first in the notebook, Markdown and PDF. New captures use the current section and recent summaries to continue a topic or start a section. Use **… > Edit note > Placement** to change a section boundary. Existing headings are preserved until you change them.
- **Study notebooks** turn a screenshot into a Markdown note. Enable Screen Explain, press **Ctrl+Shift+A** (or **Add study note** in the tray), then choose a notebook on the selection popup. Pissel remembers the destination for the session. Use the bottom dropdown to switch or create a notebook with a learning goal. In fixed input mode, a remembered shortcut proceeds after three seconds. Hover over the dropdown to pause or press Esc to cancel. You can also choose **Results > Add to notebook**. Review the screenshot and click **Check topic & add**. **Use for shortcut** opts into automatically sending future shortcut selections for the chosen notebook until stopped or the app exits.
  - Pissel keeps a pending study screenshot in memory for up to ten minutes before processing. An image already in Results stays in its existing history. Notes and goals are stored locally as plain files in the notebooks folder next to the app config.
  - The configured provider checks the chosen input against the goal. For matches, a second text request uses extracted evidence, the goal, the latest two summaries and up to six keyword matches from the same notebook. Each summary is capped at 360 characters. Both checks must accept the topic. AI judgments can be wrong. Cloud calls may be billed.
  - Search titles and summaries, edit Markdown, or delete a note or notebook. Download Markdown for a notebook or choose **Save as PDF** in the print dialog for a note or notebook.
- **Debug mode** uses your enabled Screen Explain vision model. Press **Ctrl+Alt+Shift+D**, click **Debug error** in Capture or use the tray to select the error and relevant stack frames. Choose the capture input and remove sensitive details before sending. The card shows a likely cause, suggested fix and verification steps. Select **Choose session** on the diagnosis card, then **Send prompt** or **Copy prompt**. Press **Tab** to preview the prompt. For an existing screenshot, use **Results > Debug capture > Fix prompt** to edit it.
- **Send prompt** submits the reviewed text to the visible chat in your selected Cursor, Codex, VS Code (Copilot) or Antigravity window. Open the intended conversation, choose its window once and click **Send prompt**. Pissel remembers the window until exit or a destination change. Check which conversation and agent are active before sending, since the agent may immediately edit files. Pissel uses Windows accessibility controls and requires one recognizable, empty chat input and a matching Send button. If your version does not expose these, use **Copy prompt**. Pissel brings the chosen window forward and waits for the input to clear after pressing Send. This does not confirm a server response. If submission is uncertain, check the chat before retrying.
- **Vision model pricing** appears in the model dropdown. **Free only** filters to zero-price OpenRouter models, eligible Gemini free-tier models and local Ollama models. A Gemini paid project can still incur charges. Unverified prices stay out of the filter. On fresh setup Pissel recommends an available free model using stability, vision specialization, model family, size and context where available. A saved model stays selected unless you choose a different one or filter it out. Click **Save changes** to apply.
- **Free-tier API keys** are available through the links in Screen Explain settings. Select [Google AI Studio](https://aistudio.google.com/apikey) for an eligible Gemini free-tier project or [OpenRouter](https://openrouter.ai/settings/keys) for a model with a :free suffix. Check provider limits and data handling before sending private material.
- **Screen Memory** is opt-in. Enable it in the sidebar to retain Results captures and optionally import the current session. Search combines exact text, dates and related English phrases. The bundled 8 MB int8 Potion model runs locally on CPU. The first text query indexes existing captures automatically. Encrypted screenshot files and the encrypted vector cache live under `%LOCALAPPDATA%\Pissel\ScreenMemory`. **Ask AI** uses the provider configured for Screen Explain after you review the text and press **Send text**. Pause saving or clear the archive from Screen Memory.
- **Screen Explain** is a separate opt-in action. On first open, choose **Yes, set it up** to jump to its settings or **Not now** to skip the introduction. In Settings select OpenAI, Gemini, OpenRouter or local Ollama, paste your API key and choose from the automatically retrieved vision models. Ollama checks installed models without a key. Use **Test connection** to check a small generated image before enabling and saving. A cloud test may incur a charge. OpenAI and Gemini candidates are filtered by model family, so test your selection to confirm image support. Windows Credential Manager stores one key per cloud provider. Press **Ctrl+Shift+Q** or use **Explain selection** in the tray. Your chosen input goes to that provider, which may charge for usage. Avoid sensitive content. Escape cancels selection or closes the answer card. This action skips capture history. Copy is manual.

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
- Opens the desktop dashboard and starts the Windows system tray icon.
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
**Pinned Memory** keeps important screenshots available in Screen Memory. Open a capture and select **Pin**, then use the **Pinned** filter for search or Ask AI. Pins are encrypted with the Windows account and removed when the capture is deleted.
