# AI Integrations & MCP Guide

Pixel → Structure embeds a **localhost-only Streamable HTTP MCP server** directly inside the desktop application. No separate server process or terminal commands are required for normal use.

## Quick Start (GUI)

1. Launch `pixel.exe`.
2. Open **Integrations** in the sidebar.
3. Toggle **Enable AI Integration** ON.
   - The server binds strictly to `127.0.0.1:<port>/mcp` (default `43817`).
   - Status transitions transparently between `stopped`, `starting`, `running`, `restarting`, and `error`.
4. Click **Connect** on your IDE card (**VS Code / GitHub Copilot**, **Claude Code**, or **Cursor**).
5. Review the exact side-by-side JSON merge preview before confirming. Unrelated configuration keys and other MCP servers are always preserved.
6. Click **Test Connection** to run a live `initialize` + `tools/list` JSON-RPC verification check against the running local server.

## Exposed MCP Tools

Pixel → Structure exposes exactly 6 scoped tools — **no arbitrary filesystem access** and **no arbitrary shell execution**:

| Tool | Approval Required? | Description |
| --- | --- | --- |
| `capture_screen` | **Yes (explicit GUI prompt)** | Opens the region selection overlay, runs offline OCR + layout, returns structured context. |
| `extract_screen_context` | **Yes (explicit GUI prompt)** | Captures a region and returns `markdown`, `json`, or `both`. |
| `get_selected_region` | No (session read-only) | Returns the latest capture's screen bounds and Markdown. |
| `get_last_capture` | No (session read-only) | Returns the latest capture's Markdown and structured JSON. |
| `export_capture` | No (session read-only) | Exports the latest capture in `markdown` or `json` format. |
| `get_capture_metadata` | No (session read-only) | Returns dimensions, element counts, confidence, engine, and processing timings. |

## Honest Integration States

Each IDE card reports four distinct states instead of conflating them:

- **Installed**: Detected executable or user config directory on this machine.
- **Configured**: `pixel-to-structure` entry exists in the client's MCP JSON configuration file.
- **Connected**: Observed a live MCP session whose `clientInfo.name` matches the client while the server is running.
- **Verified**: Live `initialize` + `tools/list` probe succeeded against the running server.

## Supported Client Config Formats

### VS Code / GitHub Copilot (`%APPDATA%\Code\User\mcp.json`)

```json
{
  "servers": {
    "pixel-to-structure": {
      "type": "http",
      "url": "http://127.0.0.1:43817/mcp"
    }
  }
}
```

### Claude Code (`~/.claude.json`)

```json
{
  "mcpServers": {
    "pixel-to-structure": {
      "type": "http",
      "url": "http://127.0.0.1:43817/mcp"
    }
  }
}
```

### Cursor (`~/.cursor/mcp.json`)

```json
{
  "mcpServers": {
    "pixel-to-structure": {
      "url": "http://127.0.0.1:43817/mcp"
    }
  }
}
```

### Stdio-Only MCP Clients

For clients that do not yet support Streamable HTTP directly, Pixel ships an integrated stdio bridge adapter inside `pixel-cli.exe`:

```json
{
  "mcpServers": {
    "pixel-to-structure": {
      "command": "C:\\path\\to\\pixel-cli.exe",
      "args": ["-mcp-stdio", "-mcp-endpoint", "http://127.0.0.1:43817/mcp"]
    }
  }
}
```

This adapter forwards newline-delimited JSON-RPC over stdio to the running desktop app's localhost MCP server without launching a second server instance.

## Two Context Workflows

- **User-initiated ("Send to AI")**: Capture a region, inspect it in the Result Viewer, and click **Send to AI**. Structured context is copied to the clipboard for immediate paste AND available to connected MCP clients via `get_last_capture`.
- **AI-initiated**: Ask your AI assistant to inspect something on screen. When it calls `capture_screen` or `extract_screen_context`, Pixel shows an explicit **Approve / Deny** modal before opening the capture overlay.

## Security & Privacy

- Bound strictly to `127.0.0.1` with non-localhost `Origin` headers rejected (`403 Forbidden`) to prevent DNS rebinding / CSRF.
- The desktop UI API requires a per-session random authentication token (`X-Pixel-Token`).
- Screenshot images remain in memory and are never transmitted to external AI services or persisted to disk unless you explicitly save/export them.
