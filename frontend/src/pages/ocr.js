import { api } from "../services/api.js";
import { escapeHTML, icons, openModal } from "../components/ui.js";

function formatBytes(bytes) {
  const b = Number(bytes || 0);
  if (b <= 0) return "0 MB";
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(0)} KB`;
  if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(1)} MB`;
  return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function formatETA(sec) {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  if (s <= 0) return "";
  if (s < 60) return `${s}s left`;
  const m = Math.floor(s / 60);
  const r = s % 60;
  return `${m}m ${r}s left`;
}

const ACTIVE_PHASES = new Set([
  "downloading",
  "verifying",
  "installing",
  "installing_runtime",
  "initializing_model",
]);

function modelBadgeClass(status) {
  return ({
    active: "success",
    ready: "info",
    downloaded: "info",
    downloading: "info",
    installing: "info",
    failed: "danger",
    not_downloaded: "warning",
  }[status] || "");
}

function modelStatusLabel(status) {
  return ({
    active: "Active",
    ready: "Ready",
    downloaded: "Downloaded",
    downloading: "Downloading",
    installing: "Installing",
    failed: "Failed",
    not_downloaded: "Not downloaded",
  }[status] || status);
}

function confirmDependencyInstall(engine, plan, selectedPython, actions) {
  const missing = (plan.packages || []).filter((pkg) => !pkg.already_satisfied);
  const ready = Boolean(plan.can_install_deps && selectedPython && selectedPython === plan.selected_python);
  openModal({
    title: `Check ${escapeHTML(plan.engine_name || engine)} Requirements`,
    bodyHTML: `
      ${plan.info_notice ? `<p>${escapeHTML(plan.info_notice)}</p>` : ""}
      <p style="margin-top:0"><strong>Selected Python:</strong> <code>${escapeHTML(selectedPython || "Select and save a Python executable first")}</code></p>
      <ul>${(plan.packages || []).map((pkg) => `<li><strong>${escapeHTML(pkg.pinned_spec)}</strong> — ${escapeHTML(pkg.approx_download_mb)}${pkg.already_satisfied ? ` · installed (${escapeHTML(pkg.installed_version)})` : ""}</li>`).join("")}</ul>
      <div class="card" style="padding:10px;background:var(--bg-subtle)">
        <div><strong>Estimated package download:</strong> ${escapeHTML(plan.approx_download_summary || "Unavailable")}</div>
        <div><strong>Model download:</strong> ${escapeHTML(plan.model_download_summary || "Separate; not included")}</div>
        <div><strong>Expected dependency disk usage:</strong> ${escapeHTML(plan.expected_disk_usage || "Unavailable")}</div>
        <div><strong>Runtime RAM:</strong> ${escapeHTML(plan.approx_ram_budget || "Unavailable")}</div>
        <div><strong>Acceleration:</strong> CPU${engine === "paddle_ocr" ? " with optional DirectML" : ""}</div>
      </div>
      ${plan.install_blocked_reason ? `<p class="badge info">${escapeHTML(plan.install_blocked_reason)}</p>` : ""}
      <p style="font-size:12px;color:var(--text-secondary);margin-bottom:0">Downloads go into an app-managed venv based on the selected Python. Python is never downloaded and model storage remains separate.</p>
    `,
    footerButtons: [
      { label: "Cancel" },
      ...(ready ? [{
        label: plan.all_satisfied || missing.length === 0 ? "Verify Existing Dependencies" : "Install Dependencies",
        className: "btn-primary",
        onClick: () => actions.installOCRDependencies(engine, selectedPython),
      }] : []),
    ],
  });
}

// Strict mapping required for every model card state:
function modelActionHTML(m, prog) {
  switch (m.status) {
    case "downloading":
      return `
        <button class="btn btn-sm" disabled type="button">Downloading ${Math.round(prog?.percent || 0)}%…</button>
        <button class="btn btn-danger btn-sm" data-cancel-engine="${escapeHTML(m.engine_id)}" type="button">Cancel</button>
      `;
    case "installing":
      return `
        <button class="btn btn-sm" disabled type="button">Installing...</button>
        <button class="btn btn-danger btn-sm" data-cancel-engine="${escapeHTML(m.engine_id)}" type="button">Cancel</button>
      `;
    case "downloaded":
      return `<button class="btn btn-primary btn-sm" data-install-model-engine="paddle_ocr" data-install-model-id="${escapeHTML(m.model_id)}" type="button">Finish setup</button>`;
    case "ready":
      return `<button class="btn btn-primary btn-sm" data-apply-engine="${escapeHTML(m.engine_id)}" data-apply-model="${escapeHTML(m.model_id)}" data-apply-profile="${escapeHTML(m.profile || "balanced")}" type="button">Apply</button>`;
    case "active":
      return "";
    case "failed":
      return `<button class="btn btn-primary btn-sm" data-install-model-engine="${escapeHTML(m.engine_id)}" data-install-model-id="${escapeHTML(m.model_id)}" type="button">Retry</button>`;
    default:
      return `<button class="btn btn-primary btn-sm" data-install-model-engine="${escapeHTML(m.engine_id)}" data-install-model-id="${escapeHTML(m.model_id)}" type="button">Download</button>`;
  }
}

export function updateSetupProgress(p) {
  const panel = document.querySelector(".setup-progress");
  if (!panel || !ACTIVE_PHASES.has(p.state)) return false;
  const percent = Math.max(0, Math.min(100, Math.round(p.percent || 0)));
  panel.querySelector("#setup-message").textContent = p.message || "Preparing model...";
  panel.querySelector(".progress-fill").style.transform = `scaleX(${percent / 100})`;
  panel.querySelector("button").hidden = !p.can_cancel;
  panel.querySelector("#setup-stats").textContent = [
    percent + "%", p.bytes_total && `${formatBytes(p.bytes_done)} / ${formatBytes(p.bytes_total)}`,
    p.speed_bytes_per_sec && `${formatBytes(p.speed_bytes_per_sec)}/s`, formatETA(p.eta_seconds)
  ].filter(Boolean).join(" \u00b7 ");
  return true;
}

export function renderOCREngines(container, ctx) {
  const { state, actions } = ctx;
  const engines = state.ocr_engines || [];
  const models = state.ocr_models || [];
  const hw = state.ocr_hardware || {};
  const storage = state.ocr_storage || { models_dir: "", total_bytes: 0, items: [] };
  const activeID = state.ocr_active_engine || state.config?.ocr?.engine || "paddle_ocr";
  const activeCfg = state.ocr_active_config || state.config?.ocr || { profile: "balanced", execution: "auto", language: "", model_id: "" };
  const activeModelID = activeCfg.model_id || "";
  const restoreWarn = state.ocr_restore_warning || "";
  const progressMap = state.ocr_install_progress || {};
  const testResults = state.ocr_test_results || {};
  const diagnostics = state.ocr_diagnostics || [];
  const history = state.history || [];
  const lastCap = history.find((c) => c.id === state.selectedCaptureId) || history[0];
  const comp = state.ocr_comparison || null;

  const winEngine = engines.find((e) => e.id === "windows_ocr");
  const paddleEngine = engines.find((e) => e.id === "paddle_ocr");
  const tessEngine = engines.find((e) => e.id === "tesseract");
  const easyEngine = engines.find((e) => e.id === "easy_ocr");
  const docTREngine = engines.find((e) => e.id === "doctr");
  const paddleRT = state.ocr_runtime || paddleEngine?.runtime_status || {};
  const dependencyPlan = state.ocr_dependency_plan || {};
  const selectedPython = state.config?.ocr?.python_path || dependencyPlan.selected_python || "";
  const paddleProg = progressMap.paddle_ocr;
  const paddleBusy = Boolean(paddleProg && ACTIVE_PHASES.has(paddleProg.state));
  const paddleModels = models.filter(m => m.engine_id === "paddle_ocr").map(m =>
    paddleBusy && paddleProg.target === m.model_id
      ? { ...m, status: paddleProg.state === "downloading" ? "downloading" : "installing" }
      : m);
  paddleModels.sort((a,b) => Number(b.model_id === "ppocr-v5-server") - Number(a.model_id === "ppocr-v5-server"));
  const tessModels = models.filter((m) => m.engine_id === "tesseract");
  const paddleTest = testResults.paddle_ocr;
  const winTest = testResults.windows_ocr;

  const compareOptions = [
    { value: "windows_ocr:", label: "Windows OCR (Native)" },
    ...paddleModels.map((m) => ({ value: `paddle_ocr:${m.model_id}`, label: `PaddleOCR — ${m.model_id}` })),
    { value: "tesseract:", label: "Tesseract OCR" },
  ];

  const checkPill = (ok, okLabel, failLabel) =>
    `<span class="badge ${ok ? "success" : "warning"}">${ok ? icons.check : ""} ${escapeHTML(ok ? okLabel : failLabel)}</span>`;

  container.innerHTML = `
    <div class="ocr-page ${container.querySelector(".ocr-page") ? "" : "page-enter"}">
      <div class="page-header">
        <div>
          <h1 class="page-title">OCR engines</h1>
          <p class="page-subtitle">Download a model, then apply it to future captures.</p>
        </div>
        <button class="btn btn-sm" id="ocr-refresh-btn" type="button">Refresh</button>
      </div>

      ${restoreWarn ? `
        <div class="card" style="margin-bottom:16px;border-color:var(--accent)">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap">
            <div style="font-size:13px;color:var(--text-secondary)"><strong>PaddleOCR setup</strong> ${escapeHTML(restoreWarn)}</div>
            <button class="btn btn-sm" data-select-engine="windows_ocr" type="button">Keep Windows OCR</button>
          </div>
        </div>
      ` : ""}

      <section class="card" style="margin-bottom:18px">
        <div class="section-heading">
          <span>PaddleOCR models</span>
          <span class="badge">On disk &middot; ${formatBytes(storage.total_bytes || 0)}</span>
        </div>
        <div style="font-size:12px;color:var(--text-secondary);margin-bottom:12px">
          ${paddleRT.valid ? "" : "First setup takes a few minutes and needs 64-bit Python 3.10-3.12."}
          ${!paddleRT.valid && dependencyPlan.python_detected !== undefined && !dependencyPlan.detected_pythons?.some(x => x.compatible_paddle) ? '<p class="badge warning">Install a compatible Python once to enable PaddleOCR.</p>' : ""}
        </div>
        ${paddleBusy ? `<div class="setup-progress" role="status">
          <div><span class="ocr-spinner"></span><strong id="setup-message">${escapeHTML(paddleProg.message)}</strong>
          <button class="btn btn-sm" data-cancel-engine="paddle_ocr" type="button">Cancel</button></div>
          <div class="progress-track"><div class="progress-fill"></div></div>
          <small id="setup-stats"></small></div>` : ""}
        <div class="grid-2">
          ${paddleModels.map((m) => `
            <div class="card model-option ${m.active ? "is-active" : ""}">
              <div class="integration-head" style="margin-bottom:8px">
                <div>
                  <strong style="font-size:13.5px">${escapeHTML(m.name)}</strong>
                  <div class="model-caption">${m.profile === "accuracy" ? "Higher accuracy" : "Fast captures"} &middot; ${formatBytes(m.size_bytes)}</div>
                </div>
                <span class="badge ${modelBadgeClass(m.status)}">${escapeHTML(modelStatusLabel(m.status))}</span>
              </div>
              <details class="fold" id="model-${escapeHTML(m.model_id)}"><summary>Model details</summary><p>${escapeHTML(m.description)}</p></details>
              ${m.last_error && m.status === "failed" && !paddleBusy ? `<p class="model-error">${escapeHTML(m.last_error)}</p>` : ""}
              <div class="btn-row">
                ${paddleBusy ? "" : modelActionHTML(m, paddleProg)}
                ${(m.status === "ready" || m.status === "active") && !paddleBusy
                  ? `<button class="btn btn-sm" data-test-model-engine="paddle_ocr" data-test-model-id="${escapeHTML(m.model_id)}" type="button">Test Model</button>`
                  : ""}
                ${!m.active && !paddleBusy && (m.det_downloaded || m.rec_downloaded) && m.status !== "downloading" && m.status !== "installing"
                  ? `<button class="btn btn-danger btn-sm" data-rm-model-engine="paddle_ocr" data-rm-model-id="${escapeHTML(m.model_id)}" type="button">Remove</button>`
                  : ""}
              </div>
            </div>
          `).join("")}
        </div>
      </section>

      <details class="fold" id="ocr-hardware"><summary>Hardware, GPU and language</summary>
      <section class="card" style="margin-bottom:18px">
        <div class="section-heading"><span>Hardware & Active Defaults</span><span class="badge info">Active: ${escapeHTML(activeID)}${activeModelID ? ` · ${escapeHTML(activeModelID)}` : ""}</span></div>
        <div class="grid-3" style="margin-bottom:12px">
          <div>
            <div class="resource-label">CPU</div>
            <div class="resource-val">${hw.logical_cpus || 0} logical cores (${escapeHTML(hw.arch || "amd64")})</div>
          </div>
          <div>
            <div class="resource-label">System RAM</div>
            <div class="resource-val">${hw.available_ram_mb ? `${(hw.available_ram_mb / 1024).toFixed(1)} GB free` : "—"} / ${hw.total_ram_mb ? `${(hw.total_ram_mb / 1024).toFixed(1)} GB total` : "—"}</div>
          </div>
          <div>
            <div class="resource-label">GPU Acceleration</div>
            <div class="resource-val">${hw.gpu_detected ? `${escapeHTML(hw.gpu_name)}${hw.gpu_memory_mb ? ` (${hw.gpu_memory_mb} MB)` : ""}` : "CPU only"}</div>
          </div>
        </div>
        <div class="grid-2" style="margin-bottom:0">
          <div>
            <div class="resource-label" style="margin-bottom:4px">Execution Provider</div>
            <select class="select" id="ocr-exec-sel" style="width:100%;min-width:0">
              <option value="auto" ${activeCfg.execution === "auto" ? "selected" : ""}>Auto (GPU when installed)</option>
              <option value="cpu" ${activeCfg.execution === "cpu" ? "selected" : ""}>CPU Only</option>
              <option value="gpu" ${activeCfg.execution === "gpu" ? "selected" : ""}>Prefer GPU (DirectML)</option>
            </select>
          </div>
          <div>
            <div class="resource-label" style="margin-bottom:4px">Default Language</div>
            <input class="input" id="ocr-lang-input" style="width:100%;min-width:0" value="${escapeHTML(activeCfg.language || "")}" placeholder="Auto / en-US / eng / en" />
          </div>
        </div>
        ${activeID === "paddle_ocr" ? `<div class="btn-row" style="margin-top:12px">
          <button class="btn btn-primary btn-sm" id="apply-provider" type="button" ${state.ocrApplying || paddleBusy ? "disabled" : ""}>${state.ocrApplying ? "Applying..." : "Apply settings"}</button>
          <span class="badge info">${paddleEngine?.active_backend === "gpu" ? "GPU (DirectML)" : paddleEngine?.active_backend === "cpu" ? "CPU" : "Loading model..."}</span>
          <span style="font-size:12px;color:var(--text-secondary)">${!hw.gpu_compatible ? "No compatible DirectX 12 adapter detected." : paddleEngine?.gpu_installed ? "CPU fallback is automatic." : "Prefer GPU installs DirectML and a local converter (about 140 MB). First setup may take several minutes."}</span>
        </div>` : ""}
      </section>
      </details>

      <section class="grid-2" style="margin-bottom:18px">
        <div class="card engine-card ${activeID === "windows_ocr" ? "active" : ""}">
          <div class="integration-head">
            <div>
              <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
                <h3 class="integration-name">Windows OCR</h3>
              </div>
              <p class="integration-desc">Built into Windows. Works offline.</p>
            </div>
            <span class="badge ${winEngine?.runtime_ready ? "success" : "warning"}">${winEngine?.runtime_ready ? "Ready" : "Unavailable"}</span>
          </div>
          <details class="fold" id="windows-runtime"><summary>Engine details</summary>
            <p>Native Windows OCR &middot; No download &middot; 20&ndash;60 MB RAM</p>
          </details>
          <div class="btn-row">
            ${activeID === "windows_ocr"
              ? `<span class="badge success">${icons.check} ${restoreWarn ? "Temporary" : "Active"}</span>`
              : `<button class="btn btn-primary btn-sm" data-select-engine="windows_ocr" type="button">Apply</button>`}
            <button class="btn btn-sm" data-test-engine="windows_ocr" type="button" ${winEngine?.can_test ? "" : "disabled"}>Test Engine</button>
          </div>
          ${winTest ? renderTestCard(winTest) : ""}
        </div>

        <div class="card engine-card ${activeID === "paddle_ocr" ? "active" : ""}">
          <div class="integration-head">
            <div>
              <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
                <h3 class="integration-name">PaddleOCR Engine</h3>
                ${activeID === "paddle_ocr" ? `<span class="badge success">Active Default</span>` : `<span class="badge">Isolated Runtime</span>`}
              </div>
              <p class="integration-desc">Setup reuses compatible Python packages.</p>
            </div>
            <span class="badge">${paddleRT.valid ? "Ready" : "Automatic setup"}</span>
          </div>

          <details id="runtime-options" ${container.querySelector("#runtime-options")?.open ? "open" : ""}><summary>Advanced setup</summary>
          <div class="status-pills">
            <span class="badge info">${dependencyPlan.python_compatible
              ? `Python: Compatible${dependencyPlan.selected_python_version ? ` (${escapeHTML(dependencyPlan.selected_python_version)})` : ""}`
              : dependencyPlan.python_detected ? "Python: Incompatible" : "Python Required"}</span>
            ${checkPill(Boolean(paddleRT.paddleocr_installed), `PaddleOCR: Installed${paddleRT.paddleocr_version ? ` (${paddleRT.paddleocr_version})` : ""}`, "PaddleOCR: Missing")}
            ${checkPill(Boolean(paddleRT.paddle_installed), `PaddlePaddle: Installed${paddleRT.paddle_version ? ` (${paddleRT.paddle_version})` : ""}`, "PaddlePaddle: Missing")}
            ${checkPill(Boolean(paddleRT.last_test_passed), `Inference test: Passed${paddleRT.last_test_ms ? ` (${paddleRT.last_test_ms} ms)` : ""}`, "Inference test: Pending")}
          </div>

          <div style="font-size:12px;color:var(--text-secondary)">
            <label for="ocr-python-select"><strong>Python executable (requires ${escapeHTML(dependencyPlan.supported_python || "Python 3.10–3.12, 64-bit")}):</strong></label>
            <select class="select" id="ocr-python-select" style="width:100%;margin-top:5px" ${dependencyPlan.detected_pythons?.length ? "" : "disabled"}>
              ${dependencyPlan.detected_pythons?.length
                ? `${selectedPython ? "" : `<option value="" selected>Select a detected Python installation</option>`}${dependencyPlan.detected_pythons.map((python) => `<option value="${escapeHTML(python.path)}" ${python.path === selectedPython ? "selected" : ""}>Python ${escapeHTML(python.version)} · ${escapeHTML(python.arch)} · ${escapeHTML(python.path)}</option>`).join("")}`
                : `<option value="">No existing Python detected</option>`}
            </select>
            <div class="badge info" style="margin-top:6px">Python will not be downloaded automatically.</div>
            ${paddleRT.executable ? `<div style="margin-top:5px"><strong>Inference executable:</strong> <code style="font-family:var(--font-mono);font-size:11px">${escapeHTML(paddleRT.executable)}</code></div>` : ""}
            ${paddleRT.error_message && !paddleRT.valid && paddleRT.error_code !== "python_missing" ? `<div style="color:var(--danger);margin-top:3px"><strong>Issue:</strong> ${escapeHTML(paddleRT.error_message)}</div>` : ""}
            ${paddleBusy && paddleProg?.message ? `<div style="color:var(--accent);margin-top:3px"><strong>Progress:</strong> ${escapeHTML(paddleProg.message)}</div>` : ""}
          </div>

          <div class="btn-row">
            ${paddleBusy
              ? `<button class="btn btn-sm" disabled type="button">Installing...</button>
                 <button class="btn btn-danger btn-sm" data-cancel-engine="paddle_ocr" type="button">Cancel</button>`
              : paddleRT.valid
                ? `<button class="btn btn-sm" id="paddle-validate-btn" type="button">Validate Runtime</button>`
                : `<button class="btn btn-primary btn-sm" data-install-dependencies="paddle_ocr" type="button" ${dependencyPlan.can_install_deps && selectedPython ? "" : "disabled"}>${dependencyPlan.all_satisfied ? "Verify Existing Dependencies" : "Install Dependencies"}</button>`}
            <button class="btn btn-sm" data-test-engine="paddle_ocr" type="button" ${paddleEngine?.can_test && !paddleBusy ? "" : `disabled title="${escapeHTML(paddleEngine?.test_disabled_reason || "Runtime not ready")}"`}>Test Engine</button>
            ${activeID !== "paddle_ocr" && paddleEngine?.can_uninstall && paddleRT.kind === "venv" && !paddleBusy ? `<button class="btn btn-danger btn-sm" data-uninstall-dependencies="paddle_ocr" type="button">Uninstall Dependencies</button>` : ""}
          </div>
          ${dependencyPlan.install_blocked_reason ? `<div class="badge info" style="margin-top:8px">${escapeHTML(dependencyPlan.install_blocked_reason)}</div>` : ""}
          ${dependencyPlan.selected_python ? `<div style="font-size:11.5px;color:var(--text-muted);margin-top:5px">Selected Python: <code>${escapeHTML(dependencyPlan.selected_python)}</code></div>` : ""}
          ${(!paddleEngine?.can_test && paddleEngine?.test_disabled_reason && !paddleBusy)
            ? `<div style="font-size:11.5px;color:var(--text-muted)">Test disabled: ${escapeHTML(paddleEngine.test_disabled_reason)}</div>`
            : ""}
          </details>
          ${paddleTest ? renderTestCard(paddleTest) : ""}
        </div>
      </section>

      <details class="fold" id="ocr-languages"><summary>Tesseract and language packs</summary>
      <section class="card" style="margin-bottom:18px">
        <div class="section-heading">
          <span>Tesseract OCR</span>
          <span class="badge info">Standalone – Independent runtime</span>
        </div>
        <p class="integration-desc">${escapeHTML(tessEngine?.status_message || "No Python required. Detects existing standalone installs and manages language packs separately.")}</p>
        ${tessEngine?.runtime_path ? `<div style="font-size:11.5px;color:var(--text-secondary);margin-bottom:8px">Detected executable: <code>${escapeHTML(tessEngine.runtime_path)}</code></div>` : ""}
        <div class="btn-row" style="margin-bottom:12px">
          ${tessEngine?.can_test ? `<button class="btn btn-sm" data-test-engine="tesseract" type="button">Test Engine</button>` : ""}
          ${!tessEngine?.runtime_ready ? `<a class="btn btn-sm" href="https://github.com/UB-Mannheim/tesseract/wiki" target="_blank" rel="noopener noreferrer">Get Standalone Installer</a>` : ""}
          <span class="badge">${tessModels.filter((x) => x.det_downloaded).length} language packs downloaded</span>
        </div>
        <div class="section-heading">
          <span>Tesseract Language Packs</span>
          <span class="badge">Downloaded separately from the engine</span>
        </div>
        <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
          <select class="select" id="tess-lang-dl" style="min-width:200px">
            ${tessModels.map((m) => `<option value="${escapeHTML(m.model_id)}">${escapeHTML(m.name)} (${escapeHTML(modelStatusLabel(m.status))})</option>`).join("")}
          </select>
          <button class="btn btn-sm" id="tess-install-lang" type="button">Download Pack</button>
        </div>
      </section>
      </details>

      <details class="fold" id="ocr-experimental"><summary>Experimental engines</summary>
      <section class="grid-2" style="margin-bottom:18px">
        ${[
          ["EasyOCR", easyEngine, "Uses existing Python; CPU PyTorch dependencies can be very large."],
          ["docTR", docTREngine, "Uses existing Python; PyTorch-backed document OCR dependencies are optional."],
        ].map(([name, engine, note]) => {
          const dependencyPlan = state.ocr_dependency_plans?.[engine?.id] || {};
          const progress = state.ocr_install_progress?.[engine?.id];
          const busy = Boolean(progress && ACTIVE_PHASES.has(progress.state));
          return `
          <div class="card engine-card">
            <div class="integration-head">
              <div>
                <h3 class="integration-name">${escapeHTML(name)}</h3>
                <p class="integration-desc">${escapeHTML(engine?.description || note)}</p>
              </div>
              <span class="badge">${paddleRT.valid ? "Ready" : "Automatic setup"}</span>
            </div>
            <div class="status-pills">
              <span class="badge">Requires existing Python 3.10–3.12 (64-bit)</span>
              <span class="badge">${escapeHTML(engine?.runtime_ram_mb || "RAM depends on model")}</span>
              ${dependencyPlan.all_satisfied ? `<span class="badge success">Dependencies ready</span>` : ""}
            </div>
            <p style="font-size:12px;color:var(--text-secondary);margin-bottom:0">Install dependencies into an isolated CPU PyTorch environment with approval. The inference adapter is not yet available, so Apply and Test remain unavailable.</p>
            ${busy ? `<div style="font-size:12px;color:var(--accent);margin-top:8px">${escapeHTML(progress.message || "Installing dependencies")} (${Math.round(progress.percent || 0)}%)</div>` : ""}
            <div class="btn-row" style="margin-top:10px">
              ${busy ? `<button class="btn btn-danger btn-sm" data-cancel-engine="${escapeHTML(engine?.id || "")}" type="button">Cancel</button>` : `<button class="btn btn-sm" data-check-dependencies="${escapeHTML(engine?.id || "")}" type="button">Check Requirements</button>`}
              ${dependencyPlan.venv_exists && !busy ? `<button class="btn btn-danger btn-sm" data-uninstall-dependencies="${escapeHTML(engine?.id || "")}" type="button">Uninstall Dependencies</button>` : ""}
            </div>
          </div>
        `}).join("")}
      </section>
      </details>

      <details class="fold" id="ocr-compare"><summary>Compare models</summary>
      <section class="card" style="margin-bottom:18px">
        <div class="section-heading">
          <span>Benchmark & Compare Engines / Models</span>
          ${lastCap ? `<span class="badge">${lastCap.document?.width || 0}×${lastCap.document?.height || 0} px</span>` : ""}
        </div>
        ${!lastCap ? `
          <p class="empty-desc" style="margin:0">Capture a screen region first to compare Windows OCR, PP-OCRv5 Mobile, and PP-OCRv5 Server on the same screenshot.</p>
        ` : `
          <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;margin-bottom:10px">
            <select class="select" id="cmp-engine-a" style="min-width:220px">
              ${compareOptions.map((o, i) => `<option value="${escapeHTML(o.value)}" ${i === 0 ? "selected" : ""}>${escapeHTML(o.label)}</option>`).join("")}
            </select>
            <span style="color:var(--text-muted);font-size:12.5px">vs</span>
            <select class="select" id="cmp-engine-b" style="min-width:220px">
              ${compareOptions.map((o, i) => `<option value="${escapeHTML(o.value)}" ${i === 1 ? "selected" : ""}>${escapeHTML(o.label)}</option>`).join("")}
            </select>
            <button class="btn btn-primary btn-sm" id="cmp-run-btn" type="button">${icons.spark} Run Comparison</button>
          </div>
          ${comp ? renderComparison(comp, lastCap.id) : `<p class="empty-desc" style="margin:0">Targets execute sequentially to avoid loading multiple heavyweight models in RAM simultaneously.</p>`}
        `}
      </section>
      </details>

      <details class="fold" id="ocr-diagnostics"><summary>Diagnostics and runtime</summary>
      <section class="card">
        <div class="section-heading">
          <span>Diagnostics & Runtime Environment</span>
          <div class="btn-row">
            <button class="btn btn-sm" id="diag-copy-btn" type="button">Copy Diagnostics</button>
            <button class="btn btn-sm" id="diag-clear-btn" type="button" ${diagnostics.length === 0 ? "disabled" : ""}>Clear</button>
          </div>
        </div>
        <div style="font-size:12px;color:var(--text-secondary);margin-bottom:10px;display:flex;flex-wrap:wrap;gap:14px">
          <span><strong>Python:</strong> ${escapeHTML(paddleRT.python_version || "missing")}</span>
          <span><strong>PaddlePaddle:</strong> ${escapeHTML(paddleRT.paddle_version || "missing")}</span>
          <span><strong>PaddleOCR:</strong> ${escapeHTML(paddleRT.paddleocr_version || "missing")}</span>
          <span><strong>Pillow:</strong> ${paddleRT.pillow_installed ? "OK" : "missing"}</span>
          <span><strong>NumPy:</strong> ${paddleRT.numpy_installed ? "OK" : "missing"}</span>
        </div>
        ${diagnostics.length === 0 ? `
          <p class="empty-desc" style="margin:0">No diagnostic events recorded yet.</p>
        ` : `
          <div style="display:flex;flex-direction:column;gap:8px;max-height:300px;overflow:auto">
            ${diagnostics.slice(0, 15).map((d) => `
              <div style="padding:10px 12px;border:1px solid ${d.success ? "var(--border)" : "var(--danger-border)"};border-radius:8px;background:${d.success ? "var(--bg-subtle)" : "var(--danger-bg)"};font-size:12px">
                <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:3px">
                  <strong>${escapeHTML(d.engine_id)}${d.model_id ? ` / ${escapeHTML(d.model_id)}` : ""} · ${escapeHTML(d.operation)}</strong>
                  <span class="badge ${d.success ? "success" : "danger"}">${d.success ? "OK" : "FAILED"}${d.init_duration_ms ? ` · init ${d.init_duration_ms} ms` : ""}${d.duration_ms ? ` · ${d.duration_ms} ms` : ""}</span>
                </div>
                <div style="color:var(--text-secondary);font-size:11.5px;display:flex;flex-wrap:wrap;gap:10px">
                  ${d.runtime_version ? `<span>Ver: ${escapeHTML(d.runtime_version)}</span>` : ""}
                  ${d.exit_code !== undefined && d.exit_code !== null ? `<span>Exit: ${escapeHTML(String(d.exit_code))}</span>` : ""}
                  ${d.runtime_path ? `<span>Exe: <code>${escapeHTML(d.runtime_path)}</code></span>` : ""}
                  ${d.model_dir ? `<span>Model dir: <code>${escapeHTML(d.model_dir)}</code></span>` : ""}
                </div>
                ${d.reason ? `<div style="color:var(--danger);margin-top:4px">${escapeHTML(d.reason)}</div>` : ""}
                ${d.stderr ? `<pre class="code-viewer" style="max-height:110px;font-size:11px;margin-top:6px">${escapeHTML(d.stderr)}</pre>` : ""}
              </div>
            `).join("")}
          </div>
        `}
      </section>
      </details>
    </div>
  `;

  if (paddleBusy) updateSetupProgress(paddleProg);
  if (state.ocrApplying) {
    container.querySelectorAll("[data-apply-engine], [data-select-engine], [data-rm-model-engine], [data-install-model-engine], #tess-install-lang").forEach(btn => {
      btn.disabled = true;
      if ((btn.dataset.applyModel || btn.dataset.selectEngine || btn.dataset.currentPack) === state.ocrApplying)
        btn.innerHTML = '<span class="ocr-spinner"></span> Applying...';
    });
  }
  const readOpts = () => ({
    execution: container.querySelector("#ocr-exec-sel")?.value || "auto",
    language: container.querySelector("#ocr-lang-input")?.value.trim() || "",
  });

  container.querySelector("#apply-provider")?.addEventListener("click", () =>
    actions.applyOCRModel("paddle_ocr", activeModelID, { ...readOpts(), profile: activeCfg.profile }));
  container.querySelector("#ocr-refresh-btn")?.addEventListener("click", () => actions.refreshOCR());
  container.querySelector("#paddle-validate-btn")?.addEventListener("click", () => actions.validateOCRRuntime());
  container.querySelector("#ocr-python-select")?.addEventListener("change", (event) => {
    actions.selectOCRPython(event.target.value);
  });
  container.querySelectorAll("[data-install-dependencies]").forEach((btn) => {
    btn.addEventListener("click", () => {
      confirmDependencyInstall("paddle_ocr", dependencyPlan, selectedPython, actions);
    });
  });
  container.querySelectorAll("[data-check-dependencies]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const plan = await actions.checkOCRRequirements(btn.dataset.checkDependencies);
      if (plan) {
        confirmDependencyInstall(btn.dataset.checkDependencies, plan, selectedPython, actions);
      }
    });
  });
  container.querySelectorAll("[data-uninstall-dependencies]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const engineName = engines.find((engine) => engine.id === btn.dataset.uninstallDependencies)?.name || btn.dataset.uninstallDependencies;
      openModal({
        title: `Uninstall ${escapeHTML(engineName)} Dependencies?`,
        bodyHTML: `<p>This removes only the application-managed ${escapeHTML(engineName)} virtual environment. Downloaded models and your selected system Python will remain untouched.</p>`,
        footerButtons: [
          { label: "Cancel" },
          {
            label: "Uninstall Dependencies",
            className: "btn-danger",
            onClick: () => actions.uninstallOCRDependencies(btn.dataset.uninstallDependencies),
          },
        ],
      });
    });
  });
  container.querySelectorAll("[data-select-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.selectOCREngine(btn.dataset.selectEngine, readOpts()));
  });
  container.querySelectorAll("[data-apply-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.applyOCRModel(btn.dataset.applyEngine, btn.dataset.applyModel, {
      ...readOpts(),
      profile: btn.dataset.applyProfile || "balanced",
    }));
  });
  container.querySelectorAll("[data-install-model-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.installOCREngine(btn.dataset.installModelEngine, {
      ...readOpts(),
      model_id: btn.dataset.installModelId,
    }));
  });
  container.querySelectorAll("[data-cancel-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.cancelOCRDownload(btn.dataset.cancelEngine));
  });
  container.querySelectorAll("[data-test-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.testOCREngine(btn.dataset.testEngine, {
      ...readOpts(),
      model_id: btn.dataset.testEngine === activeID ? activeModelID : (btn.dataset.testEngine === "paddle_ocr" ? "ppocr-v5-mobile" : ""),
    }, lastCap?.id || ""));
  });
  container.querySelectorAll("[data-test-model-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.testOCREngine(btn.dataset.testModelEngine, {
      ...readOpts(),
      model_id: btn.dataset.testModelId,
    }, lastCap?.id || ""));
  });
  container.querySelectorAll("[data-rm-model-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.removeOCRModel(btn.dataset.rmModelEngine, btn.dataset.rmModelId));
  });
  container.querySelectorAll("[data-uninstall-engine]").forEach((btn) => {
    btn.addEventListener("click", () => actions.uninstallOCREngine(btn.dataset.uninstallEngine));
  });
  const packSelect = container.querySelector("#tess-lang-dl");
  const packButton = container.querySelector("#tess-install-lang");
  const selectedPack = () => tessModels.find(m => m.model_id === packSelect.value);
  function refreshPack() {
    const pack = selectedPack();
    packButton.disabled = !pack || pack.active || !!state.ocrApplying || pack.status === "downloaded";
    packButton.textContent = pack?.active ? "Active" : pack?.status === "ready" ? "Apply pack" :
      pack?.status === "downloaded" ? "Tesseract required" : "Download pack";
  }
  if (packSelect && packButton) {
    if (tessModels.some(m => m.model_id === state.ocrPack)) packSelect.value = state.ocrPack;
    packSelect.onchange = () => { state.ocrPack = packSelect.value; refreshPack(); };
    refreshPack();
    packButton.onclick = () => {
      const pack = selectedPack();
      const opts = { ...readOpts(), language: pack.model_id.replace(/^lang-/, "") };
      if (pack.status === "ready") actions.applyOCRModel("tesseract", pack.model_id, opts);
      else actions.installOCREngine("tesseract", { ...opts, model_id: pack.model_id });
    };
  }
  container.querySelector("#cmp-run-btn")?.addEventListener("click", () => {
    const parse = (raw) => {
      if (!raw) return null;
      const [engine_id, model_id] = raw.split(":");
      return { engine_id, model_id: model_id || "" };
    };
    const targets = [
      parse(container.querySelector("#cmp-engine-a")?.value),
      parse(container.querySelector("#cmp-engine-b")?.value),
    ].filter(Boolean);
    actions.compareOCREngines(lastCap.id, targets);
  });
  container.querySelector("#diag-copy-btn")?.addEventListener("click", () => {
    actions.copyText(JSON.stringify({ runtime: paddleRT, models, diagnostics }, null, 2), "Diagnostics copied to clipboard");
  });
  container.querySelector("#diag-clear-btn")?.addEventListener("click", () => actions.clearOCRDiagnostics());
}

function renderTestCard(testRes) {
  return `
    <div class="card" style="padding:10px 12px;margin-top:6px;background:${testRes.ok ? "var(--bg-subtle)" : "var(--danger-bg)"};border-color:${testRes.ok ? "var(--border)" : "var(--danger-border)"}">
      <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;font-size:12px;margin-bottom:4px">
        <strong>${testRes.ok ? "Inference Test Passed" : "Inference Test Failed"}</strong>
        <span class="badge ${testRes.ok ? "success" : "danger"}">${testRes.ok && testRes.result ? `${testRes.result.duration_ms} ms` : "Error"} · ${escapeHTML(testRes.timestamp || "")}</span>
      </div>
      ${testRes.ok ? `
        <div style="font-size:11.5px;color:var(--text-secondary);margin-bottom:4px">
          ${testRes.model_id ? `Model: <code>${escapeHTML(testRes.model_id)}</code> · ` : ""}
          Device: <code>${escapeHTML(testRes.result?.execution_provider || testRes.health?.execution_backend || "cpu")}</code>
          ${testRes.used_synthetic ? ` · Input: built-in test image` : ` · Input: latest capture`}
        </div>
        <pre class="code-viewer" style="max-height:110px;font-size:11.5px;margin:0">${escapeHTML(testRes.result?.full_text || "(no text recognized)")}</pre>
      ` : `<div style="font-size:12px;color:var(--danger)">${escapeHTML(testRes.error || testRes.health?.message || "Unknown failure")}</div>`}
    </div>
  `;
}

function renderComparison(comp, captureID) {
  return `
    <div style="font-size:11.5px;color:var(--text-muted);margin-bottom:8px">${escapeHTML(comp.note || "")}</div>
    <div class="compare-grid">
      ${(comp.entries || []).map((entry) => {
        const conf = entry.confidence_reported && entry.avg_confidence > 0
          ? `${(entry.avg_confidence * 100).toFixed(1)}% (engine-specific)`
          : "N/A (not reported)";
        const boxes = (entry.result?.lines || []).map((l) => l.bbox).filter((b) => b && b.width > 0 && b.height > 0);
        return `
          <div class="card" style="padding:14px">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
              <strong>${escapeHTML(entry.engine_name)}</strong>
              ${entry.error ? `<span class="badge danger">Unavailable</span>` : `<span class="badge success">${entry.duration_ms} ms</span>`}
            </div>
            ${entry.error ? `
              <div style="font-size:12.5px;color:var(--danger)">${escapeHTML(entry.error)}</div>
            ` : `
              <div class="status-pills" style="margin-bottom:8px">
                <span class="badge">${entry.word_count} words</span>
                <span class="badge">${entry.line_count} lines</span>
                <span class="badge">Conf: ${escapeHTML(conf)}</span>
                <span class="badge">Alloc Δ: ${entry.alloc_delta_kb} KB</span>
              </div>
              <div class="preview-box" style="margin-bottom:8px">
                <div class="bbox-stage">
                  <img src="${escapeHTML(api.imageURL(captureID))}" alt="Bounding boxes overlay" />
                  <svg viewBox="0 0 ${comp.image_width || 1} ${comp.image_height || 1}" preserveAspectRatio="none">
                    ${boxes.map((b) => `<rect x="${b.x}" y="${b.y}" width="${b.width}" height="${b.height}" fill="rgba(37,99,235,0.08)" stroke="#2563eb" stroke-width="2" />`).join("")}
                  </svg>
                </div>
              </div>
              <pre class="code-viewer" style="max-height:180px;font-size:11.5px">${escapeHTML(entry.full_text || "(empty)")}</pre>
            `}
          </div>
        `;
      }).join("")}
    </div>
  `;
}
