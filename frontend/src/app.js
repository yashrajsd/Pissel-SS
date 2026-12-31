import { showCharacter } from "./components/character.js";
import {renderGif} from "./pages/gif.js";
import {paintUpdates} from "./components/updates.js";
import {renderMemory} from "./pages/memory.js";
import {renderShell,renderHero} from "./components/shell.js";
import { renderNotebooks } from "./pages/notebooks.js";
import { beforeRender } from "./components/motion.js";
import { showExplainIntro } from "./components/explain-intro.js";
import { api, subscribeEvents } from "./services/api.js";
import { escapeHTML, icons, openModal, showToast } from "./components/ui.js";
import { renderDashboard } from "./pages/dashboard.js";
import { renderViewer } from "./pages/viewer.js";
import { renderIntegrations } from "./pages/integrations.js";
import { renderOCREngines, updateSetupProgress } from "./pages/ocr.js";
import { renderSettings } from "./pages/settings.js";

const state = {
  page: "dashboard",
  viewerTab: "plain",
  selectedCaptureId: null,
  config: {},
  ocr_status: "ready",
  ocr_active_engine: "paddle_ocr",
  ocr_active_config: {},
  ocr_hardware: {},
  ocr_engines: [],
  ocr_models: [],
  ocr_runtime: {},
  ocr_dependency_plan: {},
  ocr_dependency_plans: {},
  ocr_restore_warning: "",
  ocr_storage: { models_dir: "", total_bytes: 0, items: [] },
  ocr_diagnostics: [],
  ocr_test_results: {},
  ocr_install_progress: {},
  ocr_comparison: null,
  mcp: { state: "stopped", port: 43817, endpoint: "http://127.0.0.1:43817/mcp", clients: [] },
  integrations: [],
  history: [],
  activity: [],
  pending_approvals: [],
};

const navItems = [
  { id: "dashboard", label: "Capture", icon: icons.capture },
  { id: "notebooks", label: "Notebooks", icon: `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="4" y="3" width="16" height="18" rx="3"/><path d="M9 3v18m3-13h5m-5 4h3"/></svg>` },
  { id: "viewer", label: "Results", icon: icons.doc },
  { id: "memory", label:"Screen Memory", icon:'<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="10" cy="10" r="7"/><path d="M15 15l6 6M10 6v4l3 2"/></svg>' },
  { id:"gif", label:"GIF Maker", icon:'<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="2" y="5" width="14" height="14" rx="3"/><path d="M16 10l6-4v12l-6-4z"/></svg>' },
  { id: "ocr", label: "OCR engines", icon: icons.spark },
  { id: "integrations", label: "Connections", icon: icons.plug },
  { id: "settings", label: "Settings", icon: icons.settings },
];

const modePicker = document.getElementById("note-mode");
function syncMode(mode) {
  const options = [...modePicker.querySelectorAll("input")];
  const index = Math.max(0, options.findIndex(el=>el.value===mode));
  options[index].checked = true;
  modePicker.style.setProperty("--position",index);
  const hint = document.getElementById("study-style");
  if (hint) hint.textContent = options[index].parentElement.title;
}
modePicker.addEventListener("change", async event=>{
  const mode = event.target.value;
  modePicker.disabled = true;
  syncMode(mode);
  try {
    await api.notebooks("mode",{mode});
    state.config.note_mode = mode;
    showToast(event.target.parentElement.textContent.trim()+" selected for all notebooks","success");
  } catch(err) {showToast(err.message,"error");}
  finally {modePicker.disabled=false;syncMode(state.config.note_mode);}
});
function renderNav() {
  syncMode(state.config.note_mode);
  renderShell({items:navItems,page:state.page,count:state.history.length,navigate:id=>actions.navigate(id),reduced:state.config.reduced_motion});
  if(state.page!=="dashboard")renderHero(null);
  const dot = document.getElementById("sidebar-mcp-dot");
  const txt = document.getElementById("sidebar-mcp-text");
  dot.className = `status-dot ${state.mcp?.state || "stopped"}`;
  txt.textContent = state.mcp?.state === "running"
    ? `MCP · :${state.mcp.port}`
    : `MCP ${state.mcp?.state || "stopped"}`;
}

function renderBanner() {
  const banner = document.getElementById("capture-banner");
  const text = document.getElementById("capture-banner-text");
  if (state.ocr_status === "capturing" || state.ocr_status === "processing") {
    banner.classList.remove("hidden");
    text.textContent = state.ocr_status === "capturing"
      ? "Select a region on your screen (press Esc to cancel)..."
      : "Running offline OCR & layout analysis...";
  } else {
    banner.classList.add("hidden");
  }
}

function renderPage() {
  if(state.noteEditor && state.page==="notebooks")return;
  showCharacter(state.config?.character);
  document.documentElement.dataset.theme = state.config?.theme === "light" ? "light" : "dark";
  document.body.classList.toggle("reduced-motion", Boolean(state.config?.reduced_motion));
  const root = document.getElementById("page-root");
  state.closeGif?.();
  state.closeMemory?.();
  const finish = beforeRender(root, state);
  renderNav();
  renderBanner();
  const ctx = { state, actions };
  switch (state.page) {
    case "gif": renderGif(root,ctx);break;
    case "memory": renderMemory(root,ctx);break;
    case "viewer": renderViewer(root, ctx); break;
    case "notebooks": renderNotebooks(root,ctx);break;
    case "ocr": renderOCREngines(root, ctx); break;
    case "integrations": renderIntegrations(root, ctx); break;
    case "settings": renderSettings(root, ctx); break;
    default: renderDashboard(root, ctx);
  }
  paintUpdates(state);
  finish();
}

function showApprovalModal(req) {
  openModal({
    title: "AI Screen Capture Request",
    bodyHTML: `
      <p style="margin-top:0"><strong>${escapeHTML(req.client_name || "An AI client")}</strong> is requesting permission to run <code>${escapeHTML(req.tool)}</code> and capture a new screen region.</p>
      ${req.reason ? `<div class="card" style="padding:10px 12px;background:var(--bg-subtle);font-size:13px">${escapeHTML(req.reason)}</div>` : ""}
      <p style="font-size:12.5px;color:var(--text-secondary);margin-bottom:0">Only if you approve will the selection overlay open so you choose exactly what is captured and sent back.</p>
    `,
    footerButtons: [
      {
        label: "Deny",
        className: "btn-danger",
        onClick: async () => {
          await api.resolveApproval(req.id, false);
          showToast("Capture request denied");
        },
      },
      {
        label: "Approve & Select Region",
        className: "btn-primary",
        onClick: async () => {
          await api.resolveApproval(req.id, true);
          showToast("Approved — select a region on screen", "success");
        },
      },
    ],
  });
}

const actions = {
  async navigate(page) {
    if(state.noteEditor && !await state.noteEditor.leave())return false;
    if(page==="notebooks")state.bookID=null;
    state.page = page;
    renderPage();
  },
  selectCapture(id) {
    state.selectedCaptureId = id;
    renderPage();
  },
  async showExplainSettings(enable) {
    if(await actions.navigate("settings")===false)return;
    const section = document.querySelector(".explain-settings");
    if (enable) section.querySelector("[name=explain_enabled]").checked = true;
    section.querySelector("#vision-provider").focus({ preventScroll: true });
    section.scrollIntoView({ block: "center", behavior: "instant" });
    section.classList.add("explain-setup");
  },
  openCapture(id) {
    state.selectedCaptureId = id;
    state.page = "viewer";
    renderPage();
  },
  setViewerTab(tab) {
    state.viewerTab = tab;
    renderPage();
  },
  async triggerCapture() {
    try {
      await api.triggerCapture();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async copyCapture(id, format) {
    try {
      await api.copyCapture(id, format);
      showToast(`Copied ${format} to clipboard`, "success");
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async saveCapture(id, format) {
    try {
      const res = await api.saveCapture(id, format);
      if (res?.cancelled) return;
      showToast(`Saved to ${res.path}`, "success");
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async sendToAI(id) {
    try {
      const res = await api.sendToAI(id);
      showToast(res.message, "success");
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async copyText(text, msg = "Copied to clipboard") {
    try {
      await api.copyText(text);
      showToast(msg, "success");
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async setMCPEnabled(enabled) {
    try {
      state.mcp = enabled ? await api.startMCP() : await api.stopMCP();
      state.integrations = (await api.getState()).integrations;
      showToast(enabled ? `MCP server running on :${state.mcp.port}` : "MCP server stopped", enabled ? "success" : "default");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
      await refreshState();
    }
  },
  async restartMCP() {
    try {
      state.mcp = await api.restartMCP();
      showToast(`MCP server restarted on :${state.mcp.port}`, "success");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async toggleMCP() {
    await actions.setMCPEnabled(state.mcp?.state !== "running");
  },
  async toggleDevMode() {
    await actions.saveSettings({ ...state.config, developer_mode: !state.config?.developer_mode });
  },
  async saveSettings(nextCfg) {
    try {
      state.config = await api.saveSettings(nextCfg);
      showToast("Settings saved", "success");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async previewAndConnect(id) {
    try {
      const preview = await api.previewIntegration(id);
      openModal({
        title: `Connect ${preview.client_name}`,
        bodyHTML: `
          <p style="margin-top:0;font-size:13px;color:var(--text-secondary)">${escapeHTML(preview.summary)}</p>
          <div class="diff-grid">
            <div>
              <div class="diff-label">${preview.exists ? "Current File" : "Current File (will be created)"}</div>
              <pre class="snippet-box" style="max-height:260px">${escapeHTML(preview.current_json || "(empty)")}</pre>
            </div>
            <div>
              <div class="diff-label">Proposed Merged JSON</div>
              <pre class="snippet-box" style="max-height:260px;border-color:var(--accent)">${escapeHTML(preview.proposed_json)}</pre>
            </div>
          </div>
        `,
        footerButtons: [
          { label: "Cancel" },
          {
            label: "Confirm & Apply",
            className: "btn-primary",
            onClick: async () => {
              const res = await api.applyIntegration(id);
              state.integrations = res.integrations;
              showToast(`${preview.client_name} configured safely`, "success");
              renderPage();
            },
          },
        ],
      });
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async testIntegration(id) {
    try {
      const res = await api.testIntegration(id);
      state.integrations = res.integrations;
      showToast(res.result.message, res.result.ok ? "success" : "error");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async disconnectIntegration(id) {
    try {
      state.integrations = await api.disconnectIntegration(id);
      showToast("Integration entry removed cleanly");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async refreshOCR() {
    try {
      const s = await api.getOCRState();
      state.ocr_active_engine = s.active_engine;
      state.ocr_active_config = s.active_config || {};
      state.ocr_hardware = s.hardware;
      state.ocr_engines = s.engines;
      if (s.models) state.ocr_models = s.models;
      if (s.runtime) state.ocr_runtime = s.runtime;
      if (s.dependency_plan) state.ocr_dependency_plan = s.dependency_plan;
      state.ocr_restore_warning = s.restore_warning || "";
      if (s.storage) state.ocr_storage = s.storage;
      if (s.diagnostics) state.ocr_diagnostics = s.diagnostics;
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async validateOCRRuntime() {
    try {
      showToast("Validating isolated PaddleOCR Python packages…");
      const res = await api.validateOCRRuntime();
      if (res.runtime) state.ocr_runtime = res.runtime;
      if (res.dependency_plan) state.ocr_dependency_plan = res.dependency_plan;
      if (res.engines) state.ocr_engines = res.engines;
      if (res.models) state.ocr_models = res.models;
      if (res.diagnostics) state.ocr_diagnostics = res.diagnostics;
      showToast(res.runtime?.valid ? "PaddleOCR runtime verified!" : (res.runtime?.error_message || "Runtime validation failed"), res.runtime?.valid ? "success" : "error");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async applyOCRModel(engine, model_id, opts = {}) {
    if (state.ocrApplying) return;
    state.ocrApplying = model_id;
    renderPage();
    try {
      showToast(`Initializing & applying ${model_id}…`);
      const res = await api.applyOCRModel({ engine, model_id, ...opts });
      state.ocr_active_engine = res.active_engine;
      state.ocr_active_config = res.active_config || {};
      if (res.engines) state.ocr_engines = res.engines;
      if (res.models) state.ocr_models = res.models;
      if (res.runtime) state.ocr_runtime = res.runtime;
      if (res.diagnostics) state.ocr_diagnostics = res.diagnostics;
      state.ocr_restore_warning = "";
      state.config.ocr = { ...state.config.ocr, ...res.active_config, engine: res.active_engine };
      const backend = res.engines?.find(e => e.id === engine)?.active_backend;
      if (opts.execution === "gpu" && engine === "paddle_ocr" && backend === "cpu") {
        showToast("DirectML unavailable. PaddleOCR is using CPU.");
      } else {
        showToast(`${model_id} is active${backend ? " on " + backend.toUpperCase() : ""}`, "success");
      }
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
      await actions.refreshOCR();
    } finally {
      state.ocrApplying = "";
      if (state.page === "ocr") renderPage();
    }
  },
  async selectOCREngine(engine, opts) {
    if (state.ocrApplying) return;
    state.ocrApplying = engine;
    renderPage();
    try {
      const res = await api.selectOCREngine({ engine, ...opts });
      state.ocr_active_engine = res.active_engine;
      state.ocr_active_config = res.active_config || {};
      state.ocr_engines = res.engines;
      if (res.models) state.ocr_models = res.models;
      if (res.runtime) state.ocr_runtime = res.runtime;
      if (res.diagnostics) state.ocr_diagnostics = res.diagnostics;
      state.ocr_restore_warning = "";
      state.config.ocr = { ...state.config.ocr, ...res.active_config, engine: res.active_engine };
      const label = res.active_config?.model_id
        ? `${res.active_engine} (${res.active_config.model_id})`
        : res.active_engine;
      showToast(`Active OCR: ${label}`, "success");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
      await actions.refreshOCR();
    } finally {
      state.ocrApplying = "";
      if (state.page === "ocr") renderPage();
    }
  },
  async installOCREngine(engine, opts = {}) {
    try {
      const payload = typeof opts === "string" ? { engine, language: opts } : { engine, ...opts };
      if (engine === "paddle_ocr") {
        state.ocr_install_progress.paddle_ocr = {state: "installing", target: payload.model_id, message: "Preparing download..."};
        renderPage();
      }
      await api.installOCREngine(payload);
      showToast(`Starting setup for ${engine}…`);
    } catch (err) {
      if (engine === "paddle_ocr") {
        delete state.ocr_install_progress.paddle_ocr;
        if (state.page === "ocr") renderPage();
      }
      showToast(err.message, "error");
    }
  },
  async selectOCRPython(path) {
    try {
      const res = await api.selectOCRPython(path);
      state.config = {
        ...state.config,
        ocr: { ...(state.config.ocr || {}), python_path: res.python?.path || path },
      };
      await actions.refreshOCR();
      showToast("Selected Python executable saved", "success");
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async checkOCRRequirements(engine) {
    try {
      const plan = await api.getOCRRequirements(engine);
      state.ocr_dependency_plans[engine] = plan;
      renderPage();
      return plan;
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async installOCRDependencies(engine, pythonPath) {
    try {
      await api.installOCRDependencies({ engine, python_path: pythonPath, approved: true });
      showToast(`Installing ${engine} dependencies…`);
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async uninstallOCRDependencies(engine) {
    try {
      const res = await api.uninstallOCRDependencies(engine);
      state.ocr_engines = res.engines || state.ocr_engines;
      state.ocr_models = res.models || state.ocr_models;
      state.ocr_runtime = res.runtime || {};
      if (res.engine_id === "paddle_ocr") state.ocr_dependency_plan = res.dependency_plan || {};
      if (res.engine_id && res.dependency_plan) state.ocr_dependency_plans[res.engine_id] = res.dependency_plan;
      state.ocr_storage = res.storage || state.ocr_storage;
      showToast("App-managed OCR dependencies removed; models and system Python are untouched", "success");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async clearOCRDiagnostics() {
    try {
      const res = await api.clearOCRDiagnostics();
      state.ocr_diagnostics = res.diagnostics || [];
      showToast("Diagnostics cleared");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async cancelOCRDownload(engine) {
    try {
      await api.cancelOCRDownload(engine);
      showToast(`Cancelling ${engine} download…`);
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async removeOCRModel(engine, modelId) {
    try {
      const res = await api.removeOCRModel(engine, modelId);
      state.ocr_engines = res.engines;
      if (res.models) state.ocr_models = res.models;
      if (res.runtime) state.ocr_runtime = res.runtime;
      state.ocr_storage = res.storage;
      showToast(`Removed model ${modelId}`);
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async uninstallOCREngine(engine) {
    try {
      const res = await api.uninstallOCREngine(engine);
      state.ocr_engines = res.engines;
      if (res.models) state.ocr_models = res.models;
      if (res.runtime) state.ocr_runtime = res.runtime;
      await actions.refreshOCR();
      showToast(`Removed ${engine} files`);
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async testOCREngine(engine, opts, captureId) {
    try {
      showToast(`Running inference test on ${engine}…`);
      const res = await api.testOCREngine({ engine, ...opts, capture_id: captureId });
      if (res.engines) state.ocr_engines = res.engines;
      if (res.models) state.ocr_models = res.models;
      if (res.runtime) state.ocr_runtime = res.runtime;
      if (res.diagnostics) state.ocr_diagnostics = res.diagnostics;
      state.ocr_test_results[engine] = {
        ok: Boolean(res.ok),
        error: res.error || "",
        health: res.health || {},
        result: res.result || null,
        model_id: res.model_id || opts?.model_id || "",
        used_synthetic: Boolean(res.used_synthetic),
        timestamp: new Date().toLocaleTimeString(),
      };
      if (!res.ok) {
        showToast(`${engine}: ${res.error || res.health?.message}`, "error");
        renderPage();
        return;
      }
      const ms = res.result ? ` (${res.result.duration_ms} ms)` : "";
      showToast(`${engine} inference succeeded${ms}`, "success");
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
  async compareOCREngines(captureId, payload) {
    try {
      const body = Array.isArray(payload)
        ? { capture_id: captureId, engines: payload }
        : { capture_id: captureId, targets: payload };
      state.ocr_comparison = await api.compareOCREngines(body);
      renderPage();
    } catch (err) {
      showToast(err.message, "error");
    }
  },
};

async function refreshState() {
  const s = await api.getState();
  Object.assign(state, s);
  if (s.study_pending) state.page="notebooks";
  state.history ||= [];
  state.ocr_engines ||= [];
  state.mcp ||= {state:"stopped"};
  if (!state.selectedCaptureId && state.history.length > 0) {
    state.selectedCaptureId = state.history[0].id;
  }
  renderPage();
}

async function init() {
  document.getElementById("sidebar-mcp-pill").addEventListener("click", () => actions.navigate("integrations"));
  try {
    await refreshState();
  } catch (err) {
    document.getElementById("page-root").innerHTML = `<div class="card"><h3>Unable to connect to local backend</h3><p>${escapeHTML(err.message)}</p></div>`;
    return;
  }

  if (location.hash === "#setup-ai") {
    actions.showExplainSettings(false);
  } else if (!state.config.explain_intro_seen) {
    api.claimExplainIntro().then(({ show }) => {
      state.config.explain_intro_seen = true;
      if (show && !state.config.explain?.enabled) {
        showExplainIntro(() => actions.showExplainSettings(true),state.config.explain_hotkey);
      }
    }).catch(err => showToast(err.message, "error"));
  }

  api.getOCRRequirements("paddle_ocr").then(plan => {
    if (state.page === "ocr" && !state.ocr_runtime.valid && !plan.python_compatible && !plan.detected_pythons?.some(py => py.compatible_paddle)) {
      showToast("PaddleOCR needs 64-bit Python 3.10-3.12. Windows OCR is ready.");
    }
    if (!state.ocr_dependency_plan.selected_python) state.ocr_dependency_plan = plan;
    if (state.page === "ocr") renderPage();
  }).catch(() => {}); // Setup probes again on demand.
  subscribeEvents((evt) => {
    switch (evt.type) {
      case "updates": state.updates=evt.payload;paintUpdates(state);break;
      case "desktop_ready":
        document.title = "Pissel";
        break;
      case "desktop_focus":
        window.focus();
        break;
      case "setup_ai":
        window.focus();
        actions.showExplainSettings(false);
        break;
      case "speech_gpu":
        state.config.speech_gpu=evt.payload;
        if (evt.payload) document.querySelector(".voice-boost")?.remove();
        break;
      case "speech_fallback":
        showToast(evt.payload,"error");
        break;
      case "note_mode":
        state.config.note_mode = evt.payload;
        syncMode(evt.payload);
        break;
      case "study_pending":
        window.focus();
        actions.navigate("notebooks");
        break;
      case "study_error":
        showToast(evt.payload, "error");
        if (state.page === "notebooks") renderPage();
        break;
      case "study_saved":
        // A shortcut save should not leave the library or switch the open document.
        showToast("Study note saved", "success");
        if (state.noteEditor && state.noteEditor.book.ID===evt.payload) state.noteEditor.append().catch(err=>showToast(err.message,"error"));
        else if (state.page === "notebooks") renderPage();
        break;
      case "study_expired":
        if (state.page === "notebooks") renderPage();
        break;
      case "capture_progress":
        state.ocr_status = evt.payload?.status || "ready";
        renderBanner();
        if (state.page === "dashboard") renderPage();
        break;
      case "memory_error": showToast("Screen Memory couldn’t save this capture.","error");break;
      case "capture_complete":
        if(state.page==="memory")document.dispatchEvent(new Event("memory-added"));
        if (evt.payload) {
          state.captureSearch="";
          state.history = [evt.payload, ...state.history.filter((h) => h.id !== evt.payload.id)].slice(0, 20);
          state.selectedCaptureId = evt.payload.id;
          state.ocr_status = "ready";
          if (state.page === "dashboard" || state.page === "viewer") {
            state.page = "viewer";
            showToast(evt.payload.plain_text?.trim() ? "Capture ready" : "Capture complete", "success");
            renderPage();
          } else {
            renderBanner();
            renderNav();
          }
        }
        break;
      case "mcp_status":
        state.mcp = evt.payload;
        api.getState().then((s) => {
          state.integrations = s.integrations;
          if (["dashboard","integrations"].includes(state.page)) renderPage();
          else renderNav();
        }).catch(() => renderNav());
        break;
      case "activity":
        if (evt.payload) {
          state.activity = [evt.payload, ...state.activity].slice(0, 50);
          if (state.page === "dashboard") renderPage();
        }
        break;
      case "approval_request":
        if (evt.payload) showApprovalModal(evt.payload);
        break;
      case "config_updated":
        if (evt.payload) {
          state.config = evt.payload;
          renderPage();
        }
        break;
      case "ocr_install_progress":
        if (evt.payload?.engine_id) {
          state.ocr_install_progress[evt.payload.engine_id] = evt.payload;
          if (evt.payload.engine_id === "paddle_ocr" && updateSetupProgress(evt.payload)) break;
          if (["complete", "error", "cancelled", "uninstalled"].includes(evt.payload.phase)) {
            if (evt.payload.phase === "error") {
              showToast(evt.payload.error || evt.payload.message, "error");
            }
            if (evt.payload.engine_id !== "paddle_ocr") actions.refreshOCR();
          } else if (state.page === "ocr") {
            renderPage();
          }
        }
        break;
      case "ocr_engines_updated":
        if (evt.payload?.engine_id) delete state.ocr_install_progress[evt.payload.engine_id];
        if (evt.payload?.engines) state.ocr_engines = evt.payload.engines;
        if (evt.payload?.models) state.ocr_models = evt.payload.models;
        if (evt.payload?.runtime) state.ocr_runtime = evt.payload.runtime;
        if (evt.payload?.dependency_plan && evt.payload?.engine_id === "paddle_ocr") {
          state.ocr_dependency_plan = evt.payload.dependency_plan;
        }
        if (evt.payload?.dependency_plan && evt.payload?.engine_id) {
          state.ocr_dependency_plans[evt.payload.engine_id] = evt.payload.dependency_plan;
        }
        if (evt.payload?.storage) state.ocr_storage = evt.payload.storage;
        if (evt.payload?.diagnostics) state.ocr_diagnostics = evt.payload.diagnostics;
        if (evt.payload?.activated) {
          showToast(evt.payload.health_message, "success");
        } else if (evt.payload?.activation_failed) {
          showToast(evt.payload.health_message, "error");
        } else if (evt.payload?.ready_to_default) {
          showToast(`${evt.payload.engine_id} verified — click "Apply" on the model card to activate`, "success");
        }
        if (state.page === "ocr") renderPage();
        break;
      case "ocr_engine_changed":
        if (evt.payload) {
          state.ocr_restore_warning = "";
          state.ocr_active_engine = evt.payload.active_engine;
          if (evt.payload.active_config) state.ocr_active_config = evt.payload.active_config;
          if (evt.payload.engines) state.ocr_engines = evt.payload.engines;
          if (evt.payload.models) state.ocr_models = evt.payload.models;
          if (evt.payload.runtime) state.ocr_runtime = evt.payload.runtime;
          if (evt.payload.diagnostics) state.ocr_diagnostics = evt.payload.diagnostics;
          if (state.page === "ocr" || state.page === "dashboard") renderPage();
        }
        break;
    }
  });
}

init();
