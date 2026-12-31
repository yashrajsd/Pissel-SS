import { characterMenu, bindCharacter } from "../components/character.js";
import { voiceSettings } from "../components/speech.js";
import { shortcutSettings, bindShortcuts } from "../components/shortcuts.js";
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

      <div id="update-panel"></div>
      <form id="settings-form">
        <div class="card settings-group appearance-row">
          <div class="section-heading">Appearance</div>
          <div class="appearance-options" role="radiogroup" aria-label="Theme">
            <label><input type="radio" name="theme" value="dark" ${cfg.theme !== "light" ? "checked" : ""}/>
              <svg viewBox="0 0 24 24"><path d="M20.5 14A9 9 0 0 1 10 3.5 9 9 0 1 0 20.5 14Z"/></svg>Dark</label>
            <label><input type="radio" name="theme" value="light" ${cfg.theme === "light" ? "checked" : ""}/>
              <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5"/></svg>Light</label>
          </div>
        </div>
        ${characterMenu(cfg.character)}
        <div class="card settings-group voice-settings">
          <div class="setting-row">
            <div><div class="setting-title">Read aloud</div>
              <div class="setting-desc" id="voice-info">Offline voices. Translations prefer a matching language when installed.</div></div>
            <div class="btn-row">
              <select class="select" name="speech_voice" aria-label="Reading voice"><option value="">Automatic</option></select>
              <button class="btn" type="button" id="voice-preview" disabled>Preview</button>
            </div>
          </div>
          <div class="setting-row">
            <div><div class="setting-title">GPU acceleration for speech</div>
              <div class="setting-desc">${state.speech_gpu_available
                ? "Kokoro uses "+escapeHTML(state.ocr_hardware?.gpu_name || "DirectML")+" after warm-up. Falls back to CPU if needed."
                : "Using CPU. GPU speech requires the GPU voice pack and a compatible DirectX 12 adapter."}</div>
            </div>
            <label class="switch"><input type="checkbox" name="speech_gpu" ${cfg.speech_gpu?"checked":""} ${!state.speech_gpu_available&&!cfg.speech_gpu?"disabled":""}/><span class="switch-track"></span></label>
          </div>
        </div>
        ${shortcutSettings(cfg)}
        <div class="card settings-group">
          <div class="section-heading">Smart Screen Translator</div>
          <div class="setting-row">
            <div><div class="setting-title">Translate into</div>
              <div class="setting-desc">Source language is detected automatically. Uses Screen Explain and your AI capture input.</div></div>
            <input class="input" name="translate_language" list="translation-languages" maxlength="32" placeholder="English" value="${escapeHTML(cfg.translate_language || "English")}"/>
            <datalist id="translation-languages">
              ${["Arabic","Bengali","Chinese (Simplified)","Chinese (Traditional)","Dutch","English","French","German","Hindi","Indonesian","Italian","Japanese","Kannada","Korean","Marathi","Portuguese","Russian","Spanish","Tamil","Telugu","Turkish","Ukrainian","Urdu","Vietnamese"].map(lang=>"<option>"+lang+"</option>").join("")}
            </datalist>
          </div>
        </div>
        <div class="card settings-group">
          <div class="section-heading"><span>Capture</span></div>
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
          <div class="section-heading"><span>&#10022; Screen Explain</span><kbd data-hint="explain_hotkey"></kbd></div>
          <div class="setting-row">
            <div><div class="setting-title">Explain a selection on screen</div>
            <div class="setting-desc">Use this provider for explanations, study notes and debugging. Cloud requests may cost money.</div></div>
            <label class="switch"><input aria-label="Enable Screen Explain" type="checkbox" name="explain_enabled" ${explain.enabled ? "checked" : ""} /><span class="switch-track"></span></label>
          </div>
          <div class="setting-row">
            <div><label for="capture-input" class="setting-title">AI capture input</label>
            <div class="setting-desc">Explain, Debug and Notebooks. Review and edit local OCR text before sending, or send the image directly.</div></div>
            <select class="select" name="capture_input" id="capture-input">
              <option value="ask">Both &middot; Ask every time</option>
              <option value="ocr" ${cfg.capture_input === "ocr" ? "selected" : ""}>OCR + AI only</option>
              <option value="image" ${cfg.capture_input === "image" ? "selected" : ""}>AI only</option>
            </select>
          </div>
          <div class="setting-row debug-help">
            <div><div class="setting-title">Debug an error</div><div class="setting-desc">Select a stack trace for a diagnosis, suggested fix and prompt for Cursor or Codex. Exclude secrets from the image.</div></div>
            <kbd data-hint="debug_hotkey"></kbd>
          </div>
          <div class="setting-row">
            <label for="vision-provider" class="setting-title">Vision provider</label>
            <select class="select" id="vision-provider" name="vision_provider">
              ${Object.entries({openai:"OpenAI", gemini:"Google Gemini", openrouter:"OpenRouter", ollama:"Ollama (local)"}).map(([id,label]) => `<option value="${id}" ${provider === id ? "selected" : ""}>${label}</option>`).join("")}
            </select>
          </div>
          <div class="key-guide">
            <div><strong>Get an API key</strong>
              <a href="https://aistudio.google.com/apikey" target="_blank" rel="noopener noreferrer" data-key-provider="gemini">Google AI Studio &#8599;</a>
              <a href="https://openrouter.ai/settings/keys" target="_blank" rel="noopener noreferrer" data-key-provider="openrouter">OpenRouter &#8599;</a>
            </div>
            <p class="setting-desc">Choose a Gemini free-tier project if eligible, or an OpenRouter model ending in <code>:free</code>. Usage limits apply. Other models may cost money.</p>
          </div>
          <div class="setting-row" id="vision-credentials">
            <div><label for="vision-key" class="setting-title">Provider API key</label><div class="setting-desc">Paste a key to find models automatically. Save changes to store it in Windows Credential Manager.</div>
            <label class="setting-desc"><input type="checkbox" name="forget_key" /> Remove saved key on save</label></div>
            <input class="input" type="password" id="vision-key" maxlength="2500" autocomplete="new-password" placeholder="Leave blank to keep saved key" />
          </div>
          <div class="setting-row vision-row">
            <div><label for="vision-model" class="setting-title">Vision model</label>
              <label class="vision-free"><input type="checkbox" id="vision-free"> Free only</label>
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

        <details id="preference-3" class="settings-group fold"><summary>Startup, motion and MCP</summary>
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
        </details>
      </form>
    </div>
  `;

  const form = container.querySelector("#settings-form");
  for (const option of form.elements.theme) {
    option.onchange = () => { document.documentElement.dataset.theme = option.value; };
  }
  const key = form.querySelector("#vision-key");
  form.querySelectorAll(".setting-row").forEach(row => {
    const title = row.querySelector(".setting-title");
    const input = row.querySelector("input,select");
    if (title && input && !input.labels?.length) input.setAttribute("aria-label", title.textContent);
    if (input?.closest(".switch") && title) input.setAttribute("aria-label", title.textContent);
  });
  voiceSettings(form,cfg.speech_voice);
  const readCharacter = bindCharacter(form);
  const readShortcuts = bindShortcuts(form);
  bindVisionSetup(form, explain);
  form.addEventListener("submit", event => { event.preventDefault(); save(); });
  const save = () => {
    const f = container.querySelector("#settings-form");
    const keys = readShortcuts();
    if (!keys) return;
    if (f.explain_enabled.checked && !f.vision_model.value) {
      f.querySelector("#vision-status").scrollIntoView({ block: "center" });
      f.querySelector("#vision-status").textContent = "Select an available vision model before saving.";
      return;
    }
    const next = {
      ...cfg,
      note_mode: state.config.note_mode,
      capture_input: f.capture_input.value,
      explain: { enabled: f.explain_enabled.checked, provider: f.vision_provider.value, model: f.vision_model.value.trim() },
      explain_key: f.vision_provider.value === "ollama" ? "" : key.value.trim(),
      remove_explain_key: f.forget_key.checked,
      ...keys,
      default_format: f.default_format.value,
      auto_copy: f.auto_copy.checked,
      developer_mode: f.developer_mode.checked,
      ocr_language: f.ocr_language.value.trim(),
      auto_start_windows: f.auto_start_windows.checked,
      reduced_motion: f.reduced_motion.checked,
      theme: f.theme.value,
      character: readCharacter(),
      speech_voice: f.speech_voice.value,
      speech_gpu: f.speech_gpu.checked,
      translate_language: f.translate_language.value.trim() || "English",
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
