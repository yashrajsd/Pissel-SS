// API client communicating with the embedded localhost Go backend.

const params = new URLSearchParams(window.location.search);
const sessionToken = params.get("token") || "";

async function request(path, options = {}) {
  const headers = Object.assign(
    { "X-Pixel-Token": sessionToken },
    options.body ? { "Content-Type": "application/json" } : {},
    options.headers || {}
  );
  const res = await fetch(`/api${path}`, {
    ...options,
    headers,
    body: options.body ? JSON.stringify(options.body) : undefined,
  });
  if (res.ok && res.headers.get("Content-Type")==="image/gif") return res.blob();
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!res.ok) {
    throw new Error((data && data.error) || `Request failed (${res.status})`);
  }
  return data;
}

export const api = {
  token: sessionToken,
  voices: () => request("/speech?voices"),
  speech: body => request("/speech",body ? {method:"POST",body,keepalive:Boolean(body.Stop)} : {}),
  update: action=>request("/updates",{method:"POST",body:{action}}),
  gif: (action,options={})=>request("/gif",{method:"POST",body:{action,...options}}),
  memory: (body,signal)=>request("/memory",{method:"POST",body,signal}),
  notebooks: (path, body) => request("/notebooks/" + path, body ? { method: "POST", body } : {}),
  thumbnailURL: (id) => `/api/captures/${encodeURIComponent(id)}/thumbnail?token=${encodeURIComponent(sessionToken)}`,
  imageURL: (id) => `/api/captures/${encodeURIComponent(id)}/image?token=${encodeURIComponent(sessionToken)}`,
  selectedChat: () => request("/destinations/chat"),
  selectChat: target => request("/destinations/chat", { method: "POST", body: { target } }),
  sendDebug: (target, prompt) => request("/destinations/send", { method: "POST", body: { target, prompt } }),
  destinations: () => request("/destinations"),
  activate: id => request("/destinations/activate", { method: "POST", body: { id } }),
  getState: () => request("/state"),
  startGuide: () => request("/guide", { method: "POST" }),
  startStudy: () => request("/study", { method: "POST" }),
  startTranslate: () => request("/translate", { method: "POST" }),
  startExplain: () => request("/explain", { method: "POST" }),
  startDebug: () => request("/debug", { method: "POST" }),
  askCapture: (id, body, signal) => request(`/captures/${encodeURIComponent(id)}/ask`, {method:"POST", body, signal}),
  debugCapture: (id, { provider, model, input, text }, signal) => request(`/captures/${encodeURIComponent(id)}/debug`, { method: "POST", body: { provider, model, input, text }, signal }),
  triggerCapture: () => request("/capture", { method: "POST" }),
  copyCapture: (id, format) => request(`/captures/${encodeURIComponent(id)}/copy`, { method: "POST", body: { format } }),
  saveCapture: (id, format) => request(`/captures/${encodeURIComponent(id)}/save`, { method: "POST", body: { format } }),
  sendToAI: (id) => request(`/captures/${encodeURIComponent(id)}/send-to-ai`, { method: "POST" }),
  copyText: (text) => request("/clipboard", { method: "POST", body: { text } }),
  startMCP: () => request("/mcp/start", { method: "POST" }),
  stopMCP: () => request("/mcp/stop", { method: "POST" }),
  restartMCP: () => request("/mcp/restart", { method: "POST" }),
  previewIntegration: (id) => request(`/integrations/${encodeURIComponent(id)}/preview`, { method: "POST" }),
  applyIntegration: (id) => request(`/integrations/${encodeURIComponent(id)}/apply`, { method: "POST" }),
  testIntegration: (id) => request(`/integrations/${encodeURIComponent(id)}/test`, { method: "POST" }),
  disconnectIntegration: (id) => request(`/integrations/${encodeURIComponent(id)}/disconnect`, { method: "POST" }),
  resolveApproval: (id, approved) => request(`/approvals/${encodeURIComponent(id)}`, { method: "POST", body: { approved } }),
  visionModels: (body, signal) => request("/settings/vision-models", { method: "POST", body, signal }),
  testVision: (body, signal) => request("/settings/vision-test", { method: "POST", body, signal }),
  claimExplainIntro: () => request("/settings/explain-intro", { method: "POST" }),
  saveSettings: (cfg) => request("/settings", { method: "PUT", body: cfg }),
  getOCRState: () => request("/ocr/state"),
  getOCRDiagnostics: () => request("/ocr/diagnostics"),
  clearOCRDiagnostics: () => request("/ocr/diagnostics/clear", { method: "POST" }),
  validateOCRRuntime: () => request("/ocr/validate-runtime", { method: "POST" }),
  applyOCRModel: (payload) => request("/ocr/models/apply", { method: "POST", body: payload }),
  selectOCREngine: (payload) => request("/ocr/select", { method: "POST", body: payload }),
  installOCREngine: (payload) => request("/ocr/install", { method: "POST", body: payload }),
  selectOCRPython: (path) => request("/ocr/python/select", { method: "POST", body: { path } }),
  getOCRRequirements: (engine) => request(`/ocr/requirements?engine=${encodeURIComponent(engine)}`),
  installOCRDependencies: (payload) => request("/ocr/install-dependencies", { method: "POST", body: payload }),
  uninstallOCRDependencies: (engine) => request("/ocr/dependencies/uninstall", { method: "POST", body: { engine } }),
  cancelOCRDownload: (engine) => request("/ocr/cancel", { method: "POST", body: { engine } }),
  uninstallOCREngine: (engine) => request("/ocr/uninstall", { method: "POST", body: { engine } }),
  getOCRModels: () => request("/ocr/models"),
  removeOCRModel: (engine, model_id) => request("/ocr/models/remove", { method: "POST", body: { engine, model_id } }),
  testOCREngine: (payload) => request("/ocr/test", { method: "POST", body: payload }),
  compareOCREngines: (payload) => request("/ocr/compare", { method: "POST", body: payload }),
};

export function subscribeEvents(onEvent) {
  const url = `/api/events?token=${encodeURIComponent(sessionToken)}`;
  const es = new EventSource(url);
  es.onmessage = (msg) => {
    try {
      const evt = JSON.parse(msg.data);
      onEvent(evt);
    } catch { /* ignore malformed ping */ }
  };
  return es;
}
