import { commandGrid } from "../components/commands.js";
import {renderHero} from "../components/shell.js";
import { bindSpeech } from "../components/speech.js";
import { showToast, escapeHTML as esc, formatRelative, icons } from "../components/ui.js";
import { startDebug } from "../components/debug.js";
import { bindRoute } from "../components/route.js";
import { api } from "../services/api.js";

export function renderDashboard(container, { state, actions }) {
  const { history, config, mcp } = state;
  const current = history.find(c => c.id === state.selectedCaptureId) || history[0];
  const engine = (state.ocr_engines || []).find(e => e.id === state.ocr_active_engine)?.name ||
    ({windows_ocr:"Windows OCR", paddle_ocr:"PaddleOCR"})[state.ocr_active_engine] || state.ocr_active_engine;
  const status = state.ocr_status;
  const offerGPU = state.speech_gpu_available && !config.speech_gpu && !state.hideSpeechGPU &&
    (!config.speech_voice || config.speech_voice.startsWith("Kokoro "));
  const active = mcp.state === "running";
  const integrations = state.integrations || [];
  const title = c => (c.plain_text || c.markdown || "").trim().split(/\r?\n/)[0].slice(0, 90) || "Untitled capture";
  container.innerHTML = `
    <div class="workspace page-enter">
      <section class="capture-surface">
        <div id="hero-slot"></div>
        ${current?'<div class="route"></div>':""}
      </section>
      ${state.ocr_restore_warning ? '<button type="button" class="setup-note">Using Windows OCR · Set up PaddleOCR &rarr;</button>' : ""}
      ${current?`<div class="session-layout">
      <section class="recents">
        <div class="section-heading"><span>Recent captures</span>
          ${current ? `<span class="session-count">${history.length} this session</span>` : ""}
        </div>
        ${history.length>1?'<input type="search" id="find-capture" placeholder="Search captured text" aria-label="Search captured text"><p hidden id="no-matches">No matching captures</p>':""}
        <div class="capture-list">${history.map(c => `
          <div class="capture-line ${current.id === c.id ? "selected" : ""}">
            <button type="button" class="pick-capture" data-select="${esc(c.id)}" aria-pressed="${current.id === c.id}">
              <img src="${esc(api.thumbnailURL(c.id))}" alt="" loading="lazy">
              <span class="capture-title">${esc(title(c))}</span><time>${esc(formatRelative(c.captured_at))}</time>
            </button>
            <button class="quiet-btn" type="button" data-open-capture="${esc(c.id)}" aria-label="Open ${esc(title(c))}">Open ↗</button>
          </div>`).join("")}</div>
      </section>
      <section class="text-peek">
          <div class="section-heading"><span>Text preview</span>
            <button type="button" class="quiet-btn" id="listen-preview">Listen</button>
            <button type="button" class="quiet-btn" id="copy-preview" ${current.plain_text?.trim() ? "" : "disabled"}>${icons.copy} Copy text</button>
          </div>
          <pre>${esc((current.plain_text || "").trim() || "No text detected.")}</pre>

      </section>
      </div>
      `:""}
      ${commandGrid(config,status)}
      <details class="fold" id="workspace-details"><summary>Capture settings & activity</summary>
          <div class="section-heading"><span>Capture preferences</span></div>
          <button type="button" class="preference-link" data-setting="auto_copy">
            ${icons.copy}<span>Auto-copy</span><strong>${config.auto_copy ? "On" : "Off"}</strong><span aria-hidden="true">&rsaquo;</span>
          </button>
          <button type="button" class="preference-link" data-setting="default_format">
            ${icons.save}<span>Export format</span><strong>${config.default_format === "json" ? "JSON" : "Markdown"}</strong><span aria-hidden="true">&rsaquo;</span>
          </button>
          <button type="button" class="preference-link" data-setting="ocr_language">
            ${icons.doc}<span>OCR language</span><strong>${esc(config.ocr_language || "System default")}</strong><span aria-hidden="true">&rsaquo;</span>
          </button>      ${offerGPU ? `<aside class="voice-boost" aria-label="Speech acceleration">
        <svg viewBox="0 0 48 48" aria-hidden="true" fill="currentColor">
          <path d="M21 3C23 17 28 22 42 24C28 26 23 31 21 45C19 31 14 26 0 24C14 22 19 17 21 3Z"/>
          <path class="voice-spark" d="M39 1Q40 8 47 9Q40 10 39 17Q38 10 31 9Q38 8 39 1Z"/>
          <path class="voice-spark" d="M6 34Q7 39 12 40Q7 41 6 46Q5 41 0 40Q5 39 6 34Z"/>
        </svg>
        <div><strong>Speed up text-to-speech</strong><p>Use your GPU for faster Kokoro narration on longer reads.</p></div>
        <button type="button" id="enable-speech-gpu">Enable GPU</button>
        <button type="button" id="dismiss-speech-gpu" aria-label="Dismiss for this session" title="Dismiss for this session">&times;</button>
      </aside>` : ""}

        <div class="detail-content">
          <p>${esc(engine)} · ${esc(status)} · ${config.developer_mode ? "Developer" : "Standard"} mode</p>
          <p>MCP ${esc(mcp.state)} ${active ? esc(mcp.endpoint) : ""} · ${mcp.clients?.length || 0} sessions · ${mcp.total_calls || 0} calls</p>
          <p>${integrations.filter(i=>i.configured).length} apps configured · ${integrations.filter(i=>i.verified).length} verified</p>
          <div class="btn-row">
            <button class="btn btn-sm" id="qa-toggle-dev">${config.developer_mode ? "Disable" : "Enable"} developer mode</button>
            <button class="btn btn-sm" id="qa-toggle-mcp">${active ? "Stop" : "Start"} MCP</button>
            ${history.length ? '<button class="btn btn-sm" id="qa-copy-md">Copy latest Markdown</button>' : ""}
          </div>
          <h3>Activity</h3>
          ${(state.activity || []).slice(0,7).map(a=>`<div class="log-line"><span>${esc(a.message)}</span><time>${esc(formatRelative(a.timestamp))}</time></div>`).join("") || "No activity yet"}
        </div>
      </details>
    </div>`;
  const click = (selector, fn) => container.querySelector(selector)?.addEventListener("click", fn);
  const launch = (run, needsAI=true) => async () => {
    if (needsAI && !config.explain?.enabled) return actions.showExplainSettings(true);
    try { await run(); } catch (err) { showToast(err.message, "error"); }
  };
  const commands = {
    explain: launch(api.startExplain),
    debug: () => startDebug(state,actions),
    translate: launch(api.startTranslate),
    guide: launch(api.startGuide),
    study: launch(api.startStudy,false),
    gif: () => actions.navigate("gif"),
  };
  for (const card of container.querySelectorAll("[data-command]")) {
    card.onclick = async () => {
      card.disabled = true;
      try { await commands[card.dataset.command](); }
      finally { card.disabled = false; }
    };
  }
  renderHero(container.querySelector("#hero-slot"),{
    status,engine,reduced:config.reduced_motion,hotkey:config.hotkey||"Ctrl+Shift+X",
    manage:()=>actions.navigate("ocr"),
    choices:[
      {label:"Capture",title:config.hotkey,run:()=>actions.triggerCapture()},
      {label:"Debug",title:config.debug_hotkey||"Ctrl+Alt+Shift+D",run:commands.debug},
      {label:"Translate",title:"Translate to "+(config.translate_language||"English")+" · "+(config.translate_hotkey||"Ctrl+Alt+T"),run:commands.translate},
      {label:"Explain",title:config.explain?.enabled?"Explain selection · "+(config.explain_hotkey||"Ctrl+Shift+Q"):"Set up Screen Explain",run:commands.explain},
      {label:"Notebooks",title:"Open notebooks",run:()=>actions.navigate("notebooks")}
    ]
  });
  click("#dismiss-speech-gpu",()=>{
    state.hideSpeechGPU=true;
    container.querySelector(".voice-boost")?.remove();
  });
  click("#enable-speech-gpu",async event=>{
    const button=event.currentTarget;
    button.disabled=true;
    try {
      await api.speech({GPU:true});
      state.config.speech_gpu=true;
      button.closest(".voice-boost")?.remove();
      showToast("GPU enabled for Kokoro. The first reading may take a few seconds to start.","success");
    } catch(err) { showToast(err.message,"error"); button.disabled=false; }
  });
  bindSpeech(container.querySelector("#listen-preview"),()=>({Text:current.plain_text}));
  click("#copy-preview", () => actions.copyCapture(current.id, "text"));
  container.querySelectorAll(".preference-link").forEach(button => {
    button.onclick = () => {
      actions.navigate("settings");
      const field = container.querySelector(`[name="${button.dataset.setting}"]`);
      const panel = field.closest("details");
      if (panel) panel.open = true;
      field.focus();
      field.closest(".setting-row").scrollIntoView({ block: "center" });
    };
  });
  click(".setup-note", () => actions.navigate("ocr"));
  click("#qa-toggle-dev", () => actions.toggleDevMode());
  click("#qa-toggle-mcp", () => actions.toggleMCP());
  click("#qa-copy-md", () => actions.copyCapture(history[0].id, "markdown"));
  container.querySelectorAll("[data-open-capture]").forEach(btn => btn.onclick = () => actions.openCapture(btn.dataset.openCapture));
  container.querySelectorAll("[data-select]").forEach(btn => btn.onclick = () => actions.selectCapture(btn.dataset.select));
  const search=container.querySelector("#find-capture");
  if(search){
    search.value=state.captureSearch||"";
    search.oninput=()=>{
      const query=search.value.trim().toLowerCase();
      state.captureSearch=search.value;
      let matches=0;
      container.querySelectorAll(".capture-line").forEach((row,i)=>{
        const c=history[i];
        const visible=(c.plain_text||c.markdown||"").toLowerCase().includes(query);
        row.style.display=visible?"":"none";
        if(visible)matches++;
      });
      container.querySelector("#no-matches").hidden=matches>0;
    };
    search.oninput();
  }
  if(current)bindRoute(container, state, current);
}
