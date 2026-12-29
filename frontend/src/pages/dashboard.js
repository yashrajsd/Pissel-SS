import { escapeHTML as esc, formatRelative, icons } from "../components/ui.js";
import { startDebug } from "../components/debug.js";
import { bindRoute } from "../components/route.js";
import { api } from "../services/api.js";

const artwork = `<svg class="capture-art" viewBox="0 0 230 144" fill="none" aria-hidden="true">
  <g stroke-linejoin="round">
    <g class="sheet" transform="rotate(-10 109 72)">
      <rect x="63" y="19" width="91" height="104" rx="10" stroke="#b1c1de" fill="#e7eefc"/>
      <rect x="69" y="15" width="91" height="104" rx="10" stroke="#b1c1de" fill="white"/>
      <text x="81" y="66" font-family="Georgia,serif" font-size="47" letter-spacing="-3" fill="#263c68">Aa</text>
      <path d="M84 80h60M84 90h52M84 100h36" stroke="#becbe3" stroke-linecap="round" stroke-width="4"/>
    </g>
    <rect x="47" y="31" width="134" height="72" stroke="#3969db" fill="#517eff" fill-opacity=".07" stroke-dasharray="4 3"/>
    <path class="scan" d="M48 70H181" stroke="#487bf3" stroke-width="2"/>
    <g stroke="#3867d3" stroke-width="1.6" fill="white">
      <rect x="43" y="27" width="8" height="8" rx="2"/><rect x="177" y="27" width="8" height="8" rx="2"/>
      <rect x="43" y="99" width="8" height="8" rx="2"/><rect x="177" y="99" width="8" height="8" rx="2"/>
    </g>
    <path class="pointer" d="M166 84l31 17-14 4-6 14z" fill="#172846" stroke="#fff" stroke-width="3"/>
  </g>
</svg>`;

export function renderDashboard(container, { state, actions }) {
  const { history, config, mcp } = state;
  const current = history.find(c => c.id === state.selectedCaptureId) || history[0];
  const engine = (state.ocr_engines || []).find(e => e.id === state.ocr_active_engine)?.name ||
    ({windows_ocr:"Windows OCR", paddle_ocr:"PaddleOCR"})[state.ocr_active_engine] || state.ocr_active_engine;
  const status = state.ocr_status;
  const busy = ["capturing", "processing"].includes(status);
  const hotkey = (config.hotkey || "Ctrl+Shift+X").split("+").map(k => `<kbd>${esc(k)}</kbd>`).join("");
  const active = mcp.state === "running";
  const integrations = state.integrations || [];
  const title = c => (c.plain_text || c.markdown || "").trim().split(/\r?\n/)[0].slice(0, 90) || "Untitled capture";
  container.innerHTML = `
    <div class="workspace page-enter">
      <div class="page-header">
        <h1 class="page-title">Capture</h1>
        <button class="engine-link" id="dash-ocr" title="Manage OCR engines" type="button">
          <span class="status-dot ${esc(status)}"></span>${esc(engine)} <span aria-hidden="true">›</span>
        </button>
      </div>
      ${state.ocr_restore_warning ? '<button type="button" class="setup-note">Using Windows OCR · Set up PaddleOCR &rarr;</button>' : ""}
      <section class="capture-surface">
        <div class="capture-stage">
          <div class="capture-tools">
            <h2>Screen to text</h2>
            <p>Select an area to extract text, code or tables.</p>
          <div class="debug-actions">
          <button class="btn btn-primary" id="dash-capture-btn" type="button" ${busy ? "disabled" : ""}>
            ${icons.capture} ${busy ? status === "processing" ? "Reading text…" : "Selecting…" : "Capture region"} <span class="shortcut">${hotkey}</span>
          </button>
          <button class="btn debug-trigger" type="button" title="Debug an error or stack trace (Ctrl+Alt+Shift+D)" ${busy ? "disabled" : ""}>
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><rect x="6" y="7" width="12" height="14" rx="6"/><path d="M9 7V5a3 3 0 0 1 6 0v2M3 6l4 4m10 0 4-4M2 14h4m12 0h4M3 21l4-3m10 0 4 3M12 14v7"/></svg>
            Debug error
          </button>
          </div>
          <button class="explain-shortcut" title="Screen Explain settings">${icons.spark} ${config.explain?.enabled ? "Screen Explain · Ctrl + Shift + Q" : "Set up Screen Explain"}</button>
          </div>
          <div class="capture-visual" aria-hidden="true">
            ${artwork}
            <svg class="convert-arrow" width="50" height="30" viewBox="0 0 50 30" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round">
              <path stroke-dasharray="2 5" d="M3 15h37"/><path d="m36 9 6 6-6 6"/>
            </svg>
            <div class="output-art">
              <div>${icons.doc} <span>Text</span> ${icons.check}</div>
              <i></i><i></i><i></i><i></i>
            </div>
          </div>
        </div>
        <div class="route"></div>
      </section>
      <div class="session-layout">
      <section class="recents">
        <div class="section-heading"><span>Recent captures</span>
          ${current ? `<span class="session-count">${history.length} this session</span>` : ""}
        </div>
        ${!current ? `<div class="empty-strip">${icons.doc} <span>No captures in this session yet.</span></div>` :
        `<div class="capture-list">${history.map(c => `
          <div class="capture-line ${current.id === c.id ? "selected" : ""}">
            <button type="button" class="pick-capture" data-select="${esc(c.id)}" aria-pressed="${current.id === c.id}">
              <img src="${esc(api.thumbnailURL(c.id))}" alt="" loading="lazy">
              <span class="capture-title">${esc(title(c))}</span><time>${esc(formatRelative(c.captured_at))}</time>
            </button>
            <button class="quiet-btn" type="button" data-open-capture="${esc(c.id)}" aria-label="Open ${esc(title(c))}">Open ↗</button>
          </div>`).join("")}</div>`}
      </section>
      <section class="text-peek">
        ${current ? `
          <div class="section-heading"><span>Text preview</span>
            <button type="button" class="quiet-btn" id="copy-preview" ${current.plain_text?.trim() ? "" : "disabled"}>${icons.copy} Copy text</button>
          </div>
          <pre>${esc((current.plain_text || "").trim() || "No text detected.")}</pre>` : `
          <div class="section-heading"><span>Capture preferences</span></div>
          <button type="button" class="preference-link" data-setting="auto_copy">
            ${icons.copy}<span>Auto-copy</span><strong>${config.auto_copy ? "On" : "Off"}</strong><span aria-hidden="true">&rsaquo;</span>
          </button>
          <button type="button" class="preference-link" data-setting="default_format">
            ${icons.save}<span>Export format</span><strong>${config.default_format === "json" ? "JSON" : "Markdown"}</strong><span aria-hidden="true">&rsaquo;</span>
          </button>
          <button type="button" class="preference-link" data-setting="ocr_language">
            ${icons.doc}<span>OCR language</span><strong>${esc(config.ocr_language || "System default")}</strong><span aria-hidden="true">&rsaquo;</span>
          </button>`}
      </section>
      </div>
      <details class="fold" id="workspace-details"><summary>More details</summary>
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
  click(".debug-trigger", () => startDebug(state, actions));
  click("#dash-capture-btn", () => actions.triggerCapture());
  click(".explain-shortcut", () => actions.showExplainSettings(false));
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
  click("#dash-ocr", () => actions.navigate("ocr"));
  click(".setup-note", () => actions.navigate("ocr"));
  click("#qa-toggle-dev", () => actions.toggleDevMode());
  click("#qa-toggle-mcp", () => actions.toggleMCP());
  click("#qa-copy-md", () => actions.copyCapture(history[0].id, "markdown"));
  container.querySelectorAll("[data-open-capture]").forEach(btn => btn.onclick = () => actions.openCapture(btn.dataset.openCapture));
  container.querySelectorAll("[data-select]").forEach(btn => btn.onclick = () => actions.selectCapture(btn.dataset.select));
  bindRoute(container, state, current);
}
