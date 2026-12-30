import {askCapture} from "../components/ask.js";
import { bindSpeech } from "../components/speech.js";
import { startDebug } from "../components/debug.js";
import { bindRoute } from "../components/route.js";
import { api } from "../services/api.js";
import { escapeHTML, icons, showToast } from "../components/ui.js";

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

          </div>
        </div>
        <div class="card empty-state">
          <div class="empty-icon">${icons.doc}</div>
          <p class="empty-title">No capture selected</p>
          <p class="empty-desc">Capture a region to see the image and its text here.</p>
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
          <h1 class="page-title">Results</h1>
        </div>
        <div class="btn-row">
          <select aria-label="Capture history" class="select history-picker" id="session-select">
            ${history.map((h,i) => `<option value="${escapeHTML(h.id)}" ${cap.id===h.id?"selected":""}>${escapeHTML((h.plain_text || h.markdown || "").trim().split(/\r?\n/)[0].slice(0,48) || "Capture " + (history.length-i))}</option>`).join("")}
          </select>
          <button class="btn btn-sm" id="viewer-capture-new" type="button">${icons.capture} New Capture</button>
        </div>
      </div>

      <div class="capture-tools">
        <button class="btn btn-primary" id="act-copy-text" type="button" ${cap.plain_text?.trim()?"":"disabled"}>${icons.copy} Copy text</button>
        <button class="btn" id="ask-existing" type="button">${icons.spark} Ask Pissel</button>
        <button class="btn btn-sm" id="note-existing" type="button">Add to notebook</button>
        <button class="btn btn-sm" type="button" id="listen-result">Listen</button>
      </div>
      <details class="fold more-tools"><summary>Send, debug or export</summary>
      <div class="route viewer-route"></div>
      <div class="btn-row">
        <button class="btn btn-sm" id="debug-existing" type="button">${icons.spark} Debug capture</button>
        <button class="btn btn-sm" id="act-copy-md" type="button">${icons.copy} Markdown</button>
              <button class="btn btn-sm" id="act-copy-json" type="button">${icons.copy} JSON</button>
              <button class="btn btn-sm" id="act-save-md" type="button">${icons.save} Save .md</button>
              <button class="btn btn-sm" id="act-save-json" type="button">${icons.save} Save .json</button></div></details>
      <div class="viewer-layout">
        <div style="display:flex;flex-direction:column;gap:14px">
          <div class="card">
            <div class="section-heading"><span>Original</span></div>
            <div class="preview-box">
              <img src="${escapeHTML(api.imageURL(cap.id))}" alt="Captured screen region" />
            </div>
            <details class="fold" id="capture-details"><summary>Capture details</summary>
            <p class="page-subtitle">${doc.width || 0}×${doc.height || 0} px · ${escapeHTML(meta.ocr_engine || "windows.media.ocr")} · ${meta.total_duration_ms || 0} ms · Confidence: ${escapeHTML(confLabel)}</p>
            <div style="margin-top:12px;display:flex;flex-direction:column;gap:6px;font-size:12px;color:var(--text-secondary)">
              <div><strong>Developer Mode:</strong> ${meta.developer_mode ? "Enabled" : "Off"}</div>
              <div><strong>AI Enhanced:</strong> ${meta.ai_enhanced ? escapeHTML(meta.ai_provider || "Yes") : "No (pure local OCR)"}</div>

            </div></details>
              ${(meta.warnings || []).map((w) => `<div class="badge warning">${escapeHTML(w)}</div>`).join("")}
          </div>


        </div>

        <div class="card">
          <div class="section-heading" style="margin-bottom:14px">
            <div class="tabs" role="tablist">
              <button class="tab-btn ${viewTab === "visual" ? "active" : ""}" data-tab="visual" type="button">Layout</button>
              <button class="tab-btn ${viewTab === "markdown" ? "active" : ""}" data-tab="markdown" type="button">Markdown</button>
              <button class="tab-btn ${viewTab === "json" ? "active" : ""}" data-tab="json" type="button">JSON</button>
              <button class="tab-btn ${viewTab === "plain" ? "active" : ""}" data-tab="plain" type="button">Plain text</button>
            </div>
          </div>
          <div class="result-content">${contentHTML}</div>
          ${viewTab === "visual" ? '<label class="inspect-label"><input type="checkbox" id="inspect-nodes"> Show bounding boxes and confidence</label>' : ""}
        </div>
      </div>
    </div>
  `;

  container.querySelectorAll("[data-tab]").forEach((btn) => {
    btn.addEventListener("click", () => actions.setViewerTab(btn.dataset.tab));
  });
  bindSpeech(container.querySelector("#listen-result"),()=>({Text:cap.plain_text || cap.markdown}));
  container.querySelector("#ask-existing").onclick=()=>askCapture(state,actions,cap);
  bindRoute(container, state, cap);
  container.querySelector("#note-existing").onclick = async () => {
    try {
      await api.notebooks("history",{capture: cap.id});
      actions.navigate("notebooks");
    } catch(err) { showToast(err.message,"error"); }
  };
  container.querySelector("#debug-existing").onclick = () => startDebug(state, actions, cap);
  container.querySelector("#session-select").onchange = e => actions.openCapture(e.target.value);
  container.querySelector("#viewer-capture-new").onclick = () => actions.triggerCapture();
  const inspect = container.querySelector("#inspect-nodes");
  if (inspect) {
    inspect.checked = !!state.inspect;
    const update = () => {
      state.inspect = inspect.checked;
      container.querySelector(".result-content").classList.toggle("inspect", state.inspect);
    };
    inspect.onchange = update;
    update();
  }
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
