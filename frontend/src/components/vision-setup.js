import { api } from "../services/api.js";

const preferred = { openai: "gpt-4.1-mini", gemini: "gemini-2.5-flash", openrouter: "openai/gpt-4.1-mini" };

export function bindVisionSetup(form, saved) {
  const key = form.querySelector("#vision-key");
  const provider = form.vision_provider;
  const model = form.vision_model;
  const test = form.querySelector("#vision-test");
  const refresh = form.querySelector("#vision-refresh");
  const status = form.querySelector("#vision-status");
  const forget = form.forget_key;
  let timer, pending;

  function cancel() {
    clearTimeout(timer);
    pending?.abort();
    pending = null;
  }

  function report(text, kind = "") {
    status.textContent = text;
    status.dataset.kind = kind;
    const busy = kind === "busy";
    test.disabled = busy || !model.value || forget.checked;
    refresh.disabled = busy || forget.checked;
    model.disabled = busy || !Array.from(model.options).some(option => option.value) || forget.checked;
  }

  function populate(ids, choice) {
    model.replaceChildren();
    if (!ids.length) model.add(new Option("No model selected", ""));
    else if (choice && !ids.includes(choice)) model.add(new Option("Choose a model", ""));
    for (const id of ids) model.add(new Option(id, id));
    if (ids.includes(choice)) model.value = choice;
    else if (!choice && ids.includes(preferred[provider.value])) model.value = preferred[provider.value];
  }

  const savedModel = () => provider.value === saved.provider && !key.value.trim() ? saved.model : "";

  async function run(testing) {
    cancel();
    if (!form.isConnected || forget.checked) return;
    const request = new AbortController();
    pending = request;
    const body = { provider: provider.value, key: key.value.trim() };
    const previous = model.value || savedModel();
    report(testing ? "Testing image recognition…" : "Finding vision models…", "busy");
    try {
      if (testing) {
        const result = await api.testVision({ ...body, model: previous }, request.signal);
        if (!request.signal.aborted && result.ok) report("Connected. The model recognized the test image.", "ok");
        return;
      }
      const result = await api.visionModels(body, request.signal);
      if (request.signal.aborted) return;
      if (result.needs_key) {
        populate([]);
        report("Paste your API key to load vision models.");
        return;
      }
      const ids = result.models;
      populate(ids, previous);
      if (!ids.length) {
        report(body.provider === "ollama" ? "Install a vision model in Ollama, then refresh." : "No supported vision models found for this key.", "error");
        return;
      }
      const count = ids.length + (ids.length === 1 ? " model found." : " models found.");
      if (!model.value) report("Previous model unavailable. Pick another model.", "error");
      else report(count, "ok");
    } catch (err) {
      if (request.signal.aborted) return;
      if (!testing) populate(savedModel() ? [savedModel()] : []);
      report(err.message, "error");
    }
  }

  function reset(delay) {
    cancel();
    const savedID = savedModel();
    populate(savedID ? [savedID] : []);
    key.disabled = forget.checked;
    if (forget.checked) {
      report("Save changes to remove this provider’s key.");
      return;
    }
    report("Finding vision models…", "busy");
    timer = setTimeout(() => run(false), delay);
  }

  function changeProvider() {
    key.value = "";
    forget.checked = false;
    form.querySelector("#vision-credentials").hidden = provider.value === "ollama";
    reset(0);
  }

  provider.addEventListener("change", changeProvider);
  key.addEventListener("input", () => reset(600));
  forget.addEventListener("change", () => {
    if (forget.checked) {
      form.explain_enabled.checked = false;
      key.value = "";
    }
    reset(0);
  });
  model.addEventListener("change", () => report("Ready to test."));
  refresh.addEventListener("click", () => run(false));
  test.addEventListener("click", () => run(true));
  changeProvider();
}
