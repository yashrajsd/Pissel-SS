import { bindVisionSetup } from "../components/vision-setup.js";
import { escapeHTML, icons } from "../components/ui.js";

export function renderSettings(container, ctx) {
  const { state, actions } = ctx;
  const cfg = state.config || {};
  const explain = cfg.explain || {};
  const provider = explain.provider || "openai";
  const ai = cfg.ai || {};
  const mcp = cfg.mcp || {};
  const pre = cfg.preprocess || {};

  container.innerHTML = `
    <div class="page-enter">
      <div class="page-header">
        <div>
          <h1 class="page-title">Settings</h1>

        </div>
        <button class="btn btn-primary" id="settings-save-btn" type="button">${icons.save} Save Changes</button>
      </div>

      <form id="settings-form">
        <div class="card settings-group">
          <div class="section-heading"><span>Capture</span></div>
          <div class="setting-row">
            <div><div class="setting-title">Global shortcut</div></div>
            <input class="input" name="hotkey" value="${escapeHTML(cfg.hotkey || "Ctrl+Shift+X")}" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Default export format</div></div>
            <select class="select" name="default_format">
              <option value="markdown" ${cfg.default_format === "markdown" ? "selected" : ""}>Markdown</option>
              <option value="json" ${cfg.default_format === "json" ? "selected" : ""}>Structured JSON</option>
            </select>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Auto-copy after capture</div></div>
            <label class="switch"><input type="checkbox" name="auto_copy" ${cfg.auto_copy ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Developer mode</div><div class="setting-desc">Detect code, terminal output and file paths.</div></div>
            <label class="switch"><input type="checkbox" name="developer_mode" ${cfg.developer_mode ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
        </div>

        <details id="preference-1" class="settings-group fold"><summary>Language and image processing</summary>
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
        </details>

        <div class="card settings-group explain-settings">
          <div class="section-heading"><span>&#10022; Screen Explain</span><kbd>Ctrl + Shift + Q</kbd></div>
          <div class="setting-row">
            <div><div class="setting-title">Explain a selection on screen</div>
            <div class="setting-desc">Screen Explain and Debug mode send the selected image to this provider. Cloud requests may cost money.</div></div>
            <label class="switch"><input aria-label="Enable Screen Explain" type="checkbox" name="explain_enabled" ${explain.enabled ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row debug-help">
            <div><div class="setting-title">Debug an error</div><div class="setting-desc">Select a stack trace for a diagnosis, suggested fix and prompt for Cursor or Codex. Exclude secrets from the image.</div></div>
            <kbd>Ctrl + Alt + Shift + D</kbd>
          </div>
          <div class="setting-row">
            <label for="vision-provider" class="setting-title">Vision provider</label>
            <select class="select" id="vision-provider" name="vision_provider">
              ${Object.entries({openai:"OpenAI", gemini:"Google Gemini", openrouter:"OpenRouter", ollama:"Ollama (local)"}).map(([id,label]) => `<option value="${id}" ${provider === id ? "selected" : ""}>${label}</option>`).join("")}
            </select>
          </div>
          <div class="setting-row" id="vision-credentials">
            <div><label for="vision-key" class="setting-title">Provider API key</label><div class="setting-desc">Paste a key to find models automatically. Save changes to store it in Windows Credential Manager.</div>
            <label class="setting-desc"><input type="checkbox" name="forget_key" /> Remove saved key on save</label></div>
            <input class="input" type="password" id="vision-key" maxlength="2500" autocomplete="new-password" placeholder="Leave blank to keep saved key" />
          </div>
          <div class="setting-row vision-row">
            <div><label for="vision-model" class="setting-title">Vision model</label>
              <div id="vision-status" class="setting-desc" role="status" aria-live="polite"></div>
            </div>
            <div class="vision-controls">
              <select class="select" id="vision-model" name="vision_model" aria-describedby="vision-status" disabled></select>
              <button type="button" class="btn" id="vision-refresh" title="Refresh models" aria-label="Refresh models">&#8635;</button>
            </div>
          </div>
          <div class="setting-row">
            <div class="setting-desc">Tests use a generated image and may incur a small charge.</div>
            <button type="button" class="btn" id="vision-test" disabled>Test connection</button>
          </div>
          <div class="explain-save"><button type="submit" class="btn btn-primary">${icons.save} Save changes</button></div>
        </div>

        <details id="preference-2" class="settings-group fold"><summary>AI text enhancement and privacy</summary>
          <div class="setting-row">
            <div><div class="setting-title">Enhance extracted text</div><div class="setting-desc">Off by default. Original OCR is always preserved separately.</div></div>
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
            <div><div class="setting-title">Allow external AI endpoints (explicit consent)</div><div class="setting-desc">This post-processing option sends text only. Screen Explain is separate.</div></div>
            <label class="switch"><input type="checkbox" name="ai_allow_external" ${ai.allow_external ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
        </details>

        <details id="preference-3" class="settings-group fold"><summary>Startup, appearance and MCP</summary>
          <div class="setting-row">
            <div><div class="setting-title">Local MCP server port</div><div class="setting-desc">Bound strictly to 127.0.0.1 (restart MCP after changing).</div></div>
            <input class="input" type="number" min="1024" max="65535" name="mcp_port" value="${mcp.port || 43817}" />
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Launch at Windows sign-in</div></div>
            <label class="switch"><input type="checkbox" name="auto_start_windows" ${cfg.auto_start_windows ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Reduced motion</div><div class="setting-desc">Minimizes UI transitions (OS reduced-motion preference is always respected).</div></div>
            <label class="switch"><input type="checkbox" name="reduced_motion" ${cfg.reduced_motion ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">Theme</div></div>
            <select class="select" name="theme">
              <option value="light" selected>Light (default)</option>
              <option value="dark" disabled>Dark (coming soon)</option>
            </select>
          </div>
        </details>
      </form>
    </div>
  `;

  const form = container.querySelector("#settings-form");
  const key = form.querySelector("#vision-key");
  form.querySelectorAll(".setting-row").forEach(row => {
    const title = row.querySelector(".setting-title");
    const input = row.querySelector("input,select");
    if (title && input && !input.labels?.length) input.setAttribute("aria-label", title.textContent);
    if (input?.closest(".switch") && title) input.setAttribute("aria-label", title.textContent);
  });
  bindVisionSetup(form, explain);
  form.addEventListener("submit", event => { event.preventDefault(); save(); });
  const save = () => {
    const f = container.querySelector("#settings-form");
    if (f.explain_enabled.checked && !f.vision_model.value) {
      f.querySelector("#vision-status").scrollIntoView({ block: "center" });
      f.querySelector("#vision-status").textContent = "Select an available vision model before saving.";
      return;
    }
    const next = {
      ...cfg,
      explain: { enabled: f.explain_enabled.checked, provider: f.vision_provider.value, model: f.vision_model.value.trim() },
      explain_key: f.vision_provider.value === "ollama" ? "" : key.value.trim(),
      remove_explain_key: f.forget_key.checked,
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
