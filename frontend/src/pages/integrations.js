import { escapeHTML, formatRelative, icons } from "../components/ui.js";

export function renderIntegrations(container, ctx) {
  const { state, actions } = ctx;
  const mcp = state.mcp || { state: "stopped", host: "127.0.0.1", port: 43817, endpoint: "http://127.0.0.1:43817/mcp", transport: "streamable-http", tool_count: 6, clients: [] };
  const integrations = state.integrations || [];
  const running = mcp.state === "running";

  const stateBadgeClass = {
    running: "success",
    starting: "info",
    restarting: "info",
    error: "danger",
    stopped: "",
  }[mcp.state] || "";

  const stateLabel = {
    running: "Running",
    starting: "Starting…",
    restarting: "Restarting…",
    error: "Connection error",
    stopped: "Stopped",
  }[mcp.state] || "Stopped";

  container.innerHTML = `
    <div class="page-enter">
      <div class="page-header">
        <div>
          <h1 class="page-title">AI Integrations & MCP</h1>
          <p class="page-subtitle">Manage the embedded localhost MCP server and connect your coding assistants with zero terminal commands.</p>
        </div>
      </div>

      <section class="card mcp-control-card">
        <div style="display:flex;flex-direction:column;gap:8px">
          <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
            <label class="switch" title="Enable AI Integration (starts/stops local MCP server)">
              <input type="checkbox" id="mcp-enable-toggle" ${running ? "checked" : ""} />
              <span class="switch-track"></span>
            </label>
            <strong style="font-size:15px">Enable AI Integration</strong>
            <span class="badge ${stateBadgeClass}">
              <span class="status-dot ${escapeHTML(mcp.state)}"></span>
              ${escapeHTML(stateLabel)}
            </span>
          </div>
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;font-size:12.5px;color:var(--text-secondary)">
            <span>Endpoint:</span>
            <span class="endpoint-chip">${escapeHTML(mcp.endpoint || `http://127.0.0.1:${mcp.port}/mcp`)}</span>
            <button class="btn btn-sm" id="mcp-copy-endpoint" type="button">${icons.copy} Copy</button>
            <span>Transport: <strong>${escapeHTML(mcp.transport || "streamable-http")}</strong> · ${mcp.tool_count || 6} scoped tools</span>
          </div>
          ${mcp.last_error ? `<div class="badge danger">${escapeHTML(mcp.last_error)}</div>` : ""}
        </div>

        <div class="btn-row">
          ${running
            ? `<button class="btn btn-sm" id="mcp-restart-btn" type="button">Restart</button>
               <button class="btn btn-danger btn-sm" id="mcp-stop-btn" type="button">Stop Server</button>`
            : `<button class="btn btn-primary btn-sm" id="mcp-start-btn" type="button">Start Server</button>`}
        </div>
      </section>

      <section class="card" style="margin-bottom:18px;padding:14px 18px;background:var(--bg-subtle)">
        <div style="display:flex;align-items:center;gap:10px;font-size:12.5px;color:var(--text-secondary)">
          ${icons.shield}
          <span><strong>Security guarantee:</strong> Localhost-only binding (127.0.0.1). No arbitrary shell or filesystem tools are exposed. AI-initiated fresh captures always require your explicit click to approve in this app.</span>
        </div>
      </section>

      <section class="grid-2">
        ${integrations.map((client) => `
          <div class="card integration-card">
            <div class="integration-head">
              <div>
                <h3 class="integration-name">${escapeHTML(client.name)}</h3>
                <p class="integration-desc">${escapeHTML(client.description)}</p>
              </div>
              <span class="badge">${escapeHTML(client.transport)}</span>
            </div>

            <div class="status-pills">
              <span class="badge ${client.installed ? "info" : ""}">${client.installed ? "Installed" : "Not detected"}</span>
              <span class="badge ${client.configured ? "info" : ""}">${client.configured ? "Configured" : "Not configured"}</span>
              <span class="badge ${client.connected ? "success" : ""}">${client.connected ? "Connected" : "Not connected"}</span>
              <span class="badge ${client.verified ? "success" : ""}">${client.verified ? "Verified" : "Unverified"}</span>
            </div>

            <div style="font-size:12px;color:var(--text-secondary);display:flex;flex-direction:column;gap:3px">
              ${client.config_path ? `<div><strong>Config file:</strong> <code style="font-family:var(--font-mono);font-size:11.5px">${escapeHTML(client.config_path)}</code></div>` : ""}
              ${client.last_connection ? `<div><strong>Last connection:</strong> ${escapeHTML(formatRelative(client.last_connection))}</div>` : ""}
              ${client.last_verified ? `<div><strong>Last verified:</strong> ${escapeHTML(formatRelative(client.last_verified))}</div>` : ""}
              ${client.last_error ? `<div style="color:var(--danger)"><strong>Last error:</strong> ${escapeHTML(client.last_error)}</div>` : ""}
            </div>

            <div class="btn-row">
              ${client.auto_configurable ? `
                <button class="btn btn-primary btn-sm" data-connect="${escapeHTML(client.id)}" type="button">
                  ${client.configured ? "Reconfigure" : "Connect"}
                </button>
              ` : ""}
              <button class="btn btn-sm" data-test="${escapeHTML(client.id)}" type="button">Test Connection</button>
              <button class="btn btn-sm" data-copy-snippet="${escapeHTML(client.id)}" type="button">${icons.copy} Copy Config</button>
              ${client.configured && client.auto_configurable ? `
                <button class="btn btn-danger btn-sm" data-disconnect="${escapeHTML(client.id)}" type="button">Disconnect</button>
              ` : ""}
            </div>

            <pre class="snippet-box">${escapeHTML(client.snippet || "")}</pre>
            ${client.notes ? `<div style="font-size:11.5px;color:var(--text-muted)">${escapeHTML(client.notes)}</div>` : ""}
          </div>
        `).join("")}
      </section>
    </div>
  `;

  container.querySelector("#mcp-enable-toggle")?.addEventListener("change", (e) => {
    actions.setMCPEnabled(e.target.checked);
  });
  container.querySelector("#mcp-start-btn")?.addEventListener("click", () => actions.setMCPEnabled(true));
  container.querySelector("#mcp-stop-btn")?.addEventListener("click", () => actions.setMCPEnabled(false));
  container.querySelector("#mcp-restart-btn")?.addEventListener("click", () => actions.restartMCP());
  container.querySelector("#mcp-copy-endpoint")?.addEventListener("click", () => actions.copyText(mcp.endpoint || `http://127.0.0.1:${mcp.port}/mcp`, "MCP endpoint copied"));

  container.querySelectorAll("[data-connect]").forEach((btn) => {
    btn.addEventListener("click", () => actions.previewAndConnect(btn.dataset.connect));
  });
  container.querySelectorAll("[data-test]").forEach((btn) => {
    btn.addEventListener("click", () => actions.testIntegration(btn.dataset.test));
  });
  container.querySelectorAll("[data-disconnect]").forEach((btn) => {
    btn.addEventListener("click", () => actions.disconnectIntegration(btn.dataset.disconnect));
  });
  container.querySelectorAll("[data-copy-snippet]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const target = integrations.find((i) => i.id === btn.dataset.copySnippet);
      if (target) actions.copyText(target.snippet, `${target.name} config copied`);
    });
  });
}
