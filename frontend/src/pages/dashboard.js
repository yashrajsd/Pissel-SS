import { escapeHTML, formatRelative, icons } from "../components/ui.js";

export function renderDashboard(container, ctx) {
  const { state, actions } = ctx;
  const mcp = state.mcp || { state: "stopped", tool_count: 6, clients: [] };
  const history = state.history || [];
  const activity = (state.activity || []).slice(0, 7);
  const integrations = state.integrations || [];
  const configuredCount = integrations.filter((i) => i.configured).length;
  const verifiedCount = integrations.filter((i) => i.verified).length;
  const ocrStatus = state.ocr_status || "ready";

  const mcpLabel = {
    running: "Running",
    starting: "Starting…",
    restarting: "Restarting…",
    error: "Error",
    stopped: "Stopped",
  }[mcp.state] || "Stopped";

  container.innerHTML = `
    <div class="page-enter">
      <div class="page-header">
        <div>
          <h1 class="page-title">Welcome back</h1>
          <p class="page-subtitle">Capture anything on screen, extract its structure locally, and share it with your AI coding assistant.</p>
        </div>
        <div class="btn-row">
          <button class="btn" id="dash-open-integrations" type="button">${icons.plug} Integrations</button>
          <button class="btn" id="dash-open-settings" type="button">${icons.settings} Settings</button>
        </div>
      </div>

      ${state.ocr_restore_warning ? `<div class="card btn-row" style="margin-bottom:16px">
        <span>Windows OCR is in use while PaddleOCR needs setup.</span>
        <button class="btn btn-primary btn-sm" id="dash-ocr">Set up PaddleOCR</button>
      </div>` : ""}
      <section class="hero-card">
        <div>
          <h2 class="hero-title">Turn pixels into structured context</h2>
          <p class="hero-desc">
            Select any screen region with <span class="kbd">${escapeHTML(state.config?.hotkey || "Ctrl+Shift+X")}</span> or click Capture.
            Offline OCR and layout analysis run completely in memory — nothing is saved unless you export it.
          </p>
        </div>
        <div class="btn-row">
          <button class="btn btn-primary btn-lg" id="dash-capture-btn" type="button">
            ${icons.capture}
            Capture Region
          </button>
        </div>
      </section>

      <section class="grid-3">
        <div class="card stat-card">
          <div class="stat-label">OCR Engine <span>${escapeHTML(state.ocr_engines?.find(e => e.id === state.ocr_active_engine)?.name || state.ocr_active_engine)}</span></div>
          <div class="stat-value">
            <span class="status-dot ${escapeHTML(ocrStatus)}"></span>
            ${escapeHTML(ocrStatus.charAt(0).toUpperCase() + ocrStatus.slice(1))}
          </div>
          <div class="stat-meta">100% offline · ${state.config?.developer_mode ? "Developer mode ON" : "Standard mode"}</div>
        </div>

        <div class="card stat-card">
          <div class="stat-label">MCP Server <span>Localhost</span></div>
          <div class="stat-value">
            <span class="status-dot ${escapeHTML(mcp.state)}"></span>
            ${escapeHTML(mcpLabel)}
          </div>
          <div class="stat-meta">${mcp.state === "running" ? escapeHTML(mcp.endpoint) : "Enable in Integrations to connect IDEs"}</div>
        </div>

        <div class="card stat-card">
          <div class="stat-label">AI Integrations <span>MCP clients</span></div>
          <div class="stat-value">${configuredCount} configured · ${verifiedCount} verified</div>
          <div class="stat-meta">${(mcp.clients || []).length} active session(s) · ${mcp.total_calls || 0} calls</div>
        </div>
      </section>

      <section class="grid-dash">
        <div class="card">
          <div class="section-heading">
            <span>Recent Captures</span>
            ${history.length ? `<button class="btn btn-sm" id="dash-view-latest" type="button">Open Viewer</button>` : ""}
          </div>
          ${history.length === 0 ? `
            <div class="empty-state">
              <div class="empty-icon">${icons.capture}</div>
              <p class="empty-title">No captures yet</p>
              <p class="empty-desc">Press <span class="kbd">${escapeHTML(state.config?.hotkey || "Ctrl+Shift+X")}</span> or click Capture Region to extract your first screenshot.</p>
              <button class="btn btn-primary btn-sm" id="dash-empty-capture" type="button">${icons.capture} Capture Region</button>
            </div>
          ` : `
            <div class="recent-list">
              ${history.slice(0, 6).map((c) => {
                const title = firstLine(c.plain_text || c.markdown) || `${c.document?.width || 0}×${c.document?.height || 0} capture`;
                return `
                  <button class="recent-item" data-open-capture="${escapeHTML(c.id)}" type="button">
                    <div style="min-width:0">
                      <div class="recent-title">${escapeHTML(title)}</div>
                      <div class="recent-meta">${c.document?.width || 0}×${c.document?.height || 0} px · ${c.document?.elements?.length || 0} root nodes · ${c.document?.metadata?.total_duration_ms || 0} ms</div>
                    </div>
                    <span class="badge">${escapeHTML(formatRelative(c.captured_at))}</span>
                  </button>
                `;
              }).join("")}
            </div>
          `}
        </div>

        <div style="display:flex;flex-direction:column;gap:14px">
          <div class="card">
            <div class="section-heading"><span>Quick Actions</span></div>
            <div class="btn-row">
              <button class="btn btn-sm" id="qa-toggle-dev" type="button">Dev Mode: ${state.config?.developer_mode ? "ON" : "OFF"}</button>
              <button class="btn btn-sm" id="qa-toggle-mcp" type="button">${mcp.state === "running" ? "Stop MCP" : "Start MCP"}</button>
              ${history.length ? `<button class="btn btn-sm" id="qa-copy-md" type="button">${icons.copy} Copy Last MD</button>` : ""}
            </div>
          </div>

          <div class="card">
            <div class="section-heading"><span>Recent Activity</span></div>
            ${activity.length === 0 ? `
              <p class="empty-desc" style="margin:0">Activity will appear here as you capture regions, run OCR, or connect MCP clients.</p>
            ` : `
              <div class="activity-list">
                ${activity.map((a) => `
                  <div class="activity-item">
                    <span class="status-dot ${a.kind === "error" ? "error" : a.kind === "mcp" ? "running" : "ready"}" style="margin-top:5px"></span>
                    <span>${escapeHTML(a.message)}</span>
                    <span class="activity-time">${escapeHTML(formatRelative(a.timestamp))}</span>
                  </div>
                `).join("")}
              </div>
            `}
          </div>
        </div>
      </section>
    </div>
  `;

  container.querySelector("#dash-capture-btn")?.addEventListener("click", () => actions.triggerCapture());
  container.querySelector("#dash-empty-capture")?.addEventListener("click", () => actions.triggerCapture());
  container.querySelector("#dash-open-integrations")?.addEventListener("click", () => actions.navigate("integrations"));
  container.querySelector("#dash-open-settings")?.addEventListener("click", () => actions.navigate("settings"));
  container.querySelector("#dash-view-latest")?.addEventListener("click", () => actions.openCapture(history[0].id));
  container.querySelectorAll("[data-open-capture]").forEach((btn) => {
    btn.addEventListener("click", () => actions.openCapture(btn.dataset.openCapture));
  });
  container.querySelector("#dash-ocr")?.addEventListener("click", () => actions.navigate("ocr"));
  container.querySelector("#qa-toggle-dev")?.addEventListener("click", () => actions.toggleDevMode());
  container.querySelector("#qa-toggle-mcp")?.addEventListener("click", () => actions.toggleMCP());
  container.querySelector("#qa-copy-md")?.addEventListener("click", () => actions.copyCapture(history[0].id, "markdown"));
}

function firstLine(text) {
  if (!text) return "";
  const line = text.split(/\r?\n/).map((l) => l.trim()).find(Boolean) || "";
  return line.slice(0, 72);
}
