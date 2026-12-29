import { escapeHTML, icons } from "../components/ui.js";

export function renderSettings(container, ctx) {
  const { state, actions } = ctx;
  const cfg = state.config || {};
  const ai = cfg.ai || {};
  const mcp = cfg.mcp || {};
  const pre = cfg.preprocess || {};

  container.innerHTML = `
    <div class="page-enter">
      <div class="page-header">
        <div>
          <h1 class="page-title">Settings</h1>
          <p class="page-subtitle">Configure capture shortcuts, offline OCR, export defaults, AI privacy, MCP port, and startup behavior.</p>
        </div>
        <button class="btn btn-primary" id="settings-save-btn" type="button">${icons.save} Save Changes</button>
      </div>

      <form id="settings-form">
        <div class="card settings-group">
          <div class="section-heading"><span>General & Capture</span></div>
          <div class="setting-row">
            <div><div class="setting-title">Global capture shortcut</div><div class="setting-desc">Works in the background from the Windows system tray.</div></div>
            <input class="input" name="hotkey" value="${escapeHTML(cfg.hotkey || "Ctrl+Shift+X")}" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Default export format</div><div class="setting-desc">Format copied automatically after each capture.</div></div>
            <select class="select" name="default_format">
              <option value="markdown" ${cfg.default_format === "markdown" ? "selected" : ""}>Markdown</option>
              <option value="json" ${cfg.default_format === "json" ? "selected" : ""}>Structured JSON</option>
            </select>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Auto-copy after capture</div><div class="setting-desc">Immediately copy extracted output to the Windows clipboard.</div></div>
            <label class="switch"><input type="checkbox" name="auto_copy" ${cfg.auto_copy ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Developer Mode</div><div class="setting-desc">Aggressive code, terminal, stack-trace, file path, and 9-language detection.</div></div>
            <label class="switch"><input type="checkbox" name="developer_mode" ${cfg.developer_mode ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
        </div>

        <div class="card settings-group">
          <div class="section-heading"><span>OCR & Preprocessing</span></div>
          <div class="setting-row">
            <div><div class="setting-title">OCR language tag</div><div class="setting-desc">Leave blank for system default (e.g. en-US, ru, zh-Hans-CN).</div></div>
            <input class="input" name="ocr_language" placeholder="System default" value="${escapeHTML(cfg.ocr_language || "")}" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Adaptive screenshot processing</div><div class="setting-desc">Enlarge small text, improve faint text contrast and normalize dark backgrounds.</div></div>
            <label class="switch"><input type="checkbox" name="pre_auto" ${pre.auto ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Grayscale conversion</div><div class="setting-desc">Convert image to luminance grayscale before OCR.</div></div>
            <label class="switch"><input type="checkbox" name="pre_grayscale" ${pre.grayscale ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Noise reduction</div><div class="setting-desc">Adaptive mode protects thin letters and punctuation. With adaptive mode off, the median filter can erase small text.</div></div>
            <label class="switch"><input type="checkbox" name="pre_denoise" ${pre.denoise ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
        </div>

        <div class="card settings-group">
          <div class="section-heading"><span>Optional AI Enhancement & Privacy</span></div>
          <div class="setting-row">
            <div><div class="setting-title">Enable optional AI post-processing</div><div class="setting-desc">Off by default. Original OCR is always preserved separately.</div></div>
            <label class="switch"><input type="checkbox" name="ai_enabled" ${ai.enabled ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">AI provider</div><div class="setting-desc">Use local LLM (Ollama / LM Studio) or OpenAI-compatible API.</div></div>
            <select class="select" name="ai_provider">
              <option value="none" ${ai.provider === "none" ? "selected" : ""}>None (offline only)</option>
              <option value="local" ${ai.provider === "local" ? "selected" : ""}>Local LLM</option>
              <option value="openai_compat" ${ai.provider === "openai_compat" ? "selected" : ""}>OpenAI-compatible API</option>
            </select>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Endpoint URL</div><div class="setting-desc">Example: http://127.0.0.1:11434/v1/chat/completions</div></div>
            <input class="input" name="ai_endpoint" value="${escapeHTML(ai.endpoint || "")}" placeholder="http://127.0.0.1:11434/v1/chat/completions" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Model name</div><div class="setting-desc">Model identifier used by the AI provider.</div></div>
            <input class="input" name="ai_model" value="${escapeHTML(ai.model || "")}" placeholder="llama3.2" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Allow external AI endpoints (explicit consent)</div><div class="setting-desc">Only structured text is ever sent — screenshot pixels are never uploaded.</div></div>
            <label class="switch"><input type="checkbox" name="ai_allow_external" ${ai.allow_external ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
        </div>

        <div class="card settings-group">
          <div class="section-heading"><span>MCP, Startup & Appearance</span></div>
          <div class="setting-row">
            <div><div class="setting-title">Local MCP server port</div><div class="setting-desc">Bound strictly to 127.0.0.1 (restart MCP after changing).</div></div>
            <input class="input" type="number" min="1024" max="65535" name="mcp_port" value="${mcp.port || 43817}" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Launch at Windows sign-in</div><div class="setting-desc">Adds Pixel to Structure to HKCU Run registry key.</div></div>
            <label class="switch"><input type="checkbox" name="auto_start_windows" ${cfg.auto_start_windows ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Reduced motion</div><div class="setting-desc">Minimizes UI transitions (OS reduced-motion preference is always respected).</div></div>
            <label class="switch"><input type="checkbox" name="reduced_motion" ${cfg.reduced_motion ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Theme</div><div class="setting-desc">Warm light theme is active by default. Dark mode is planned for a future release.</div></div>
            <select class="select" name="theme">
              <option value="light" selected>Light (default)</option>
              <option value="dark" disabled>Dark (coming soon)</option>
            </select>
          </div>
        </div>
      </form>
    </div>
  `;

  const save = () => {
    const f = container.querySelector("#settings-form");
    const next = {
      ...cfg,
      hotkey: f.hotkey.value.trim() || "Ctrl+Shift+X",
      default_format: f.default_format.value,
      auto_copy: f.auto_copy.checked,
      developer_mode: f.developer_mode.checked,
      ocr_language: f.ocr_language.value.trim(),
      auto_start_windows: f.auto_start_windows.checked,
      reduced_motion: f.reduced_motion.checked,
      theme: "light",
      preprocess: {
        ...pre,
        auto: f.pre_auto.checked,
        grayscale: f.pre_grayscale.checked,
        denoise: f.pre_denoise.checked,
      },
      ai: {
        ...ai,
        enabled: f.ai_enabled.checked,
        provider: f.ai_provider.value,
        endpoint: f.ai_endpoint.value.trim(),
        model: f.ai_model.value.trim(),
        allow_external: f.ai_allow_external.checked,
      },
      mcp: {
        ...mcp,
        port: parseInt(f.mcp_port.value, 10) || 43817,
      },
    };
    actions.saveSettings(next);
  };

  container.querySelector("#settings-save-btn")?.addEventListener("click", save);
}
