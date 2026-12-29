import { api } from "../services/api.js";
import { escapeHTML, icons } from "../components/ui.js";

export function renderViewer(container, ctx) {
  const { state, actions } = ctx;
  const history = state.history || [];
  const cap = history.find((c) => c.id === state.selectedCaptureId) || history[0];
  const viewTab = state.viewerTab || "visual";

  if (!cap) {
    container.innerHTML = `
      <div class="page-enter">
        <div class="page-header">
          <div>
            <h1 class="page-title">Result Viewer</h1>
            <p class="page-subtitle">Inspect extracted document hierarchy, Markdown, JSON, bounding boxes, and OCR confidence.</p>
          </div>
        </div>
        <div class="card empty-state">
          <div class="empty-icon">${icons.doc}</div>
          <p class="empty-title">No capture selected</p>
          <p class="empty-desc">Capture a screen region to inspect its structured layout, copy Markdown/JSON, or send it to your AI assistant.</p>
          <button class="btn btn-primary" id="viewer-empty-capture" type="button">${icons.capture} Capture Region</button>
        </div>
      </div>
    `;
    container.querySelector("#viewer-empty-capture")?.addEventListener("click", () => actions.triggerCapture());
    return;
  }

  const doc = cap.document || { elements: [], metadata: {} };
  const meta = doc.metadata || {};
  const confLabel = meta.average_confidence > 0 ? `${(meta.average_confidence * 100).toFixed(1)}%` : "N/A (not reported by Windows OCR)";

  let contentHTML = "";
  if (viewTab === "markdown") {
    contentHTML = `<pre class="code-viewer">${escapeHTML(cap.markdown || "")}</pre>`;
  } else if (viewTab === "json") {
    contentHTML = `<pre class="code-viewer">${escapeHTML(cap.json || "")}</pre>`;
  } else if (viewTab === "plain") {
    contentHTML = `<pre class="code-viewer">${escapeHTML(cap.plain_text || "")}</pre>`;
  } else {
    contentHTML = `<div style="max-height:540px;overflow-y:auto;padding-right:4px">${renderDocumentTree(doc.elements || [])}</div>`;
  }

  container.innerHTML = `
    <div class="page-enter">
      <div class="page-header">
        <div>
          <h1 class="page-title">Structured Result</h1>
          <p class="page-subtitle">${doc.width || 0}×${doc.height || 0} px · ${escapeHTML(meta.ocr_engine || "windows.media.ocr")} · ${meta.total_duration_ms || 0} ms · Confidence: ${escapeHTML(confLabel)}</p>
        </div>
        <div class="btn-row">
          <button class="btn btn-primary btn-sm" id="viewer-send-ai" type="button">${icons.spark} Send to AI</button>
          <button class="btn btn-sm" id="viewer-capture-new" type="button">${icons.capture} New Capture</button>
        </div>
      </div>

      <div class="viewer-layout">
        <div style="display:flex;flex-direction:column;gap:14px">
          <div class="card">
            <div class="section-heading"><span>Original Screenshot (in memory)</span></div>
            <div class="preview-box">
              <img src="${escapeHTML(api.imageURL(cap.id))}" alt="Captured screen region" />
            </div>
            <div style="margin-top:12px;display:flex;flex-direction:column;gap:6px;font-size:12px;color:var(--text-secondary)">
              <div><strong>Developer Mode:</strong> ${meta.developer_mode ? "Enabled" : "Off"}</div>
              <div><strong>AI Enhanced:</strong> ${meta.ai_enhanced ? escapeHTML(meta.ai_provider || "Yes") : "No (pure local OCR)"}</div>
              <div><strong>Saved on disk:</strong> No</div>
              ${(meta.warnings || []).map((w) => `<div class="badge warning">${escapeHTML(w)}</div>`).join("")}
            </div>
          </div>

          <div class="card">
            <div class="section-heading"><span>Export & Copy</span></div>
            <div class="btn-row">
              <button class="btn btn-sm" id="act-copy-md" type="button">${icons.copy} Markdown</button>
              <button class="btn btn-sm" id="act-copy-json" type="button">${icons.copy} JSON</button>
              <button class="btn btn-sm" id="act-copy-text" type="button">${icons.copy} Plain Text</button>
              <button class="btn btn-sm" id="act-save-md" type="button">${icons.save} Save .md</button>
              <button class="btn btn-sm" id="act-save-json" type="button">${icons.save} Save .json</button>
            </div>
          </div>

          ${history.length > 1 ? `
            <div class="card">
              <div class="section-heading"><span>Session History</span></div>
              <div class="recent-list">
                ${history.slice(0, 6).map((h) => `
                  <button class="recent-item" data-pick="${escapeHTML(h.id)}" type="button" style="${h.id === cap.id ? "border-color:var(--accent);background:var(--accent-soft)" : ""}">
                    <span class="recent-title" style="max-width:220px">${escapeHTML(h.id)} · ${h.document?.width || 0}×${h.document?.height || 0}</span>
                    <span class="badge">${h.document?.elements?.length || 0}</span>
                  </button>
                `).join("")}
              </div>
            </div>
          ` : ""}
        </div>

        <div class="card">
          <div class="section-heading" style="margin-bottom:14px">
            <div class="tabs" role="tablist">
              <button class="tab-btn ${viewTab === "visual" ? "active" : ""}" data-tab="visual" type="button">Visual Document</button>
              <button class="tab-btn ${viewTab === "markdown" ? "active" : ""}" data-tab="markdown" type="button">Markdown</button>
              <button class="tab-btn ${viewTab === "json" ? "active" : ""}" data-tab="json" type="button">JSON</button>
              <button class="tab-btn ${viewTab === "plain" ? "active" : ""}" data-tab="plain" type="button">Plain Text</button>
            </div>
            <span class="badge info">${(doc.elements || []).length} root node(s)</span>
          </div>
          ${contentHTML}
        </div>
      </div>
    </div>
  `;

  container.querySelectorAll("[data-tab]").forEach((btn) => {
    btn.addEventListener("click", () => actions.setViewerTab(btn.dataset.tab));
  });
  container.querySelectorAll("[data-pick]").forEach((btn) => {
    btn.addEventListener("click", () => actions.openCapture(btn.dataset.pick));
  });
  container.querySelector("#viewer-capture-new")?.addEventListener("click", () => actions.triggerCapture());
  container.querySelector("#viewer-send-ai")?.addEventListener("click", () => actions.sendToAI(cap.id));
  container.querySelector("#act-copy-md")?.addEventListener("click", () => actions.copyCapture(cap.id, "markdown"));
  container.querySelector("#act-copy-json")?.addEventListener("click", () => actions.copyCapture(cap.id, "json"));
  container.querySelector("#act-copy-text")?.addEventListener("click", () => actions.copyCapture(cap.id, "text"));
  container.querySelector("#act-save-md")?.addEventListener("click", () => actions.saveCapture(cap.id, "markdown"));
  container.querySelector("#act-save-json")?.addEventListener("click", () => actions.saveCapture(cap.id, "json"));
}

function renderDocumentTree(elements) {
  if (!elements.length) {
    return `<p class="empty-desc">No text elements were detected in this region.</p>`;
  }
  return elements.map((el) => renderElementNode(el)).join("");
}

function renderElementNode(el) {
  const b = el.bbox || {};
  const bboxLabel = `${b.x ?? 0},${b.y ?? 0} · ${b.width ?? 0}×${b.height ?? 0}`;
  const conf = el.confidence > 0 ? `conf ${(el.confidence * 100).toFixed(0)}%` : "";
  const lang = el.metadata?.language ? `lang:${el.metadata.language}` : "";

  const metaRow = `
    <div class="doc-meta-row">
      <span class="badge">${escapeHTML(el.type)}</span>
      ${lang ? `<span class="badge info">${escapeHTML(lang)}</span>` : ""}
      <span>bbox (${escapeHTML(bboxLabel)})</span>
      ${conf ? `<span>${escapeHTML(conf)}</span>` : ""}
    </div>
  `;

  if (el.type === "section") {
    return `
      <div class="doc-node doc-node-section">
        ${metaRow}
        ${(el.children || []).map(renderElementNode).join("")}
      </div>
    `;
  }
  if (el.type === "heading") {
    const level = Math.min(3, Math.max(1, el.metadata?.level || 2));
    const size = level === 1 ? "18px" : level === 2 ? "15.5px" : "14px";
    return `<div class="doc-node">${metaRow}<div style="font-size:${size};font-weight:650">${escapeHTML(el.text)}</div></div>`;
  }
  if (el.type === "code" || el.type === "terminal") {
    return `<div style="margin:8px 0">${metaRow}<pre class="doc-node-${escapeHTML(el.type)}" style="margin:0">${escapeHTML(el.text)}</pre></div>`;
  }
  if (el.type === "warning") {
    return `<div class="doc-node doc-node-warning">${metaRow}<div>${escapeHTML(el.text)}</div></div>`;
  }
  if (el.type === "link") {
    return `<div class="doc-node">${metaRow}<div style="color:var(--accent);word-break:break-all">${escapeHTML(el.text)}</div></div>`;
  }
  if (el.type === "table" && el.table && el.table.rows?.length) {
    const rows = el.table.rows;
    const head = el.table.has_header ? `<thead><tr>${rows[0].map((c) => `<th>${escapeHTML(c.text)}</th>`).join("")}</tr></thead>` : "";
    const bodyRows = el.table.has_header ? rows.slice(1) : rows;
    const body = `<tbody>${bodyRows.map((r) => `<tr>${r.map((c) => `<td>${escapeHTML(c.text)}</td>`).join("")}</tr>`).join("")}</tbody>`;
    return `<div class="doc-node">${metaRow}<table class="doc-table">${head}${body}</table></div>`;
  }
  if (el.type === "list") {
    return `
      <div class="doc-node">
        ${metaRow}
        ${(el.children || []).map(renderElementNode).join("")}
      </div>
    `;
  }
  return `<div class="doc-node">${metaRow}<div>${escapeHTML(el.text)}</div>${(el.children || []).map(renderElementNode).join("")}</div>`;
}
