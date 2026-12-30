import { api } from "../services/api.js";

const prices = { free:"Free", tier:"Free tier", local:"Free (local)", paid:"Paid", unknown:"Price unknown" };
const eligible = price => ["free","tier","local"].includes(price);

// Rank within the provider's image-capable catalog. These are preference
// signals, not measured accuracy or a reason to spend inference credits.
function preference(id, info) {
  const name = id.toLowerCase();
  const gemini = name.match(/gemini-(\d+(?:\.\d+)?)-flash/);
  const size = (info.size || name).match(/(?:^|[-/:])(\d+(?:\.\d+)?)\s*b\b/i);
  const stable = !/preview|experimental|:beta|(?:^|-)exp(?:-|$)/.test(name);
  const vision = /(?:^|[-/_.])(?:vl|vision|ocr|llava|pixtral|internvl)/.test(name);
  return [
    Number(name !== "openrouter/free"),
    Number(stable),
    Number(vision),
    Number(!/lite|mini|nano|tiny/.test(name)),
    Number(gemini?.[1] || 0),
    Number(size?.[1] || 0),
    info.context || 0,
  ];
}

export function rankModels(ids, metadata) {
  const models = ids.map(id => {
    const info = metadata?.[id] || {};
    const price = Object.hasOwn(prices,info.price) ? info.price : "unknown";
    return {id, price, rank:preference(id,info)};
  });
  return models.sort((a,b)=>{
    if (eligible(a.price) !== eligible(b.price)) return eligible(a.price) ? -1 : 1;
    if (eligible(a.price)) {
      for (let i=0; i<a.rank.length; i++) {
        if (a.rank[i] !== b.rank[i]) return b.rank[i]-a.rank[i];
      }
    }
    return a.id.localeCompare(b.id);
  });
}

export function bindVisionSetup(form, saved) {
  const key = form.querySelector("#vision-key");
  const provider = form.vision_provider;
  const model = form.vision_model;
  const test = form.querySelector("#vision-test");
  const refresh = form.querySelector("#vision-refresh");
  const status = form.querySelector("#vision-status");
  const forget = form.forget_key;
  const free = form.querySelector("#vision-free");
  let timer, pending, catalog = [], chosen = "";
  const labels = {tier:"Free tier depends on your Gemini project. Paid keys may be billed.",unknown:"Check pricing before use."};

  function cancel() {
    clearTimeout(timer);
    pending?.abort();
    pending = null;
  }

  function report(text, kind = "") {
    status.textContent = text;
    status.dataset.kind = kind;
    const busy = kind === "busy";
    free.disabled = busy || forget.checked;
    test.disabled = busy || !model.value || forget.checked;
    refresh.disabled = busy || forget.checked;
    model.disabled = busy || !Array.from(model.options).some(option => option.value) || forget.checked;
  }

  function populate() {
    const visible = catalog.filter(item => !free.checked || eligible(item.price));
    const best = visible.find(item=>eligible(item.price));
    const pick = visible.find(item=>item.id===chosen) || best;
    model.replaceChildren();
    if (!pick) model.add(new Option(visible.length ? "Choose a model" : free.checked ? "No free models" : "No model selected", ""));
    for (const item of visible) {
      const badge = item===best ? " \u00b7 Recommended" : "";
      model.add(new Option(prices[item.price] + " \u00b7 " + item.id + badge, item.id));
    }
    model.value = pick?.id || "";
    if (!catalog.length) return;
    if (!visible.length) {
      report("No free vision models found. Turn off Free only or switch provider.");
      return;
    }
    const count = catalog.filter(item=>eligible(item.price)).length;
    const summary = count + " free of " + catalog.length + " vision models.";
    report(labels[pick?.price] || (pick ? summary : "No free option. Choose a model to continue."),pick?"ok":"");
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
        catalog=[];
        populate();
        report("Paste your API key to load vision models.");
        return;
      }
      catalog = rankModels(result.models, result.model_info);
      populate();
      if (!catalog.length) {
        report(body.provider === "ollama" ? "Install a vision model in Ollama, then refresh." : "No supported vision models found for this key.", "error");
      }
    } catch (err) {
      if (request.signal.aborted) return;
      if (!testing) populate();
      report(err.message, "error");
    }
  }

  function reset(delay) {
    cancel();
    chosen = savedModel();
    catalog = rankModels(chosen ? [chosen] : [], {});
    populate();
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

  form.querySelectorAll("[data-key-provider]").forEach(link => {
    link.addEventListener("click", event => {
      const next = link.dataset.keyProvider;
      if (provider.value === next) return;
      if (key.value && !confirm("Switch providers and clear the unsaved key in this form?")) {
        event.preventDefault();
        return;
      }
      provider.value = next;
      changeProvider();
    });
  });
  provider.addEventListener("change", changeProvider);
  key.addEventListener("input", () => reset(600));
  forget.addEventListener("change", () => {
    if (forget.checked) {
      form.explain_enabled.checked = false;
      key.value = "";
    }
    reset(0);
  });
  free.addEventListener("change", populate);
  model.addEventListener("change", () => {
    chosen = model.value;
    const item = catalog.find(entry=>entry.id===chosen);
    report(labels[item?.price] || (chosen ? "Ready to test." : "Choose a model."));
  });
  refresh.addEventListener("click", () => run(false));
  test.addEventListener("click", () => run(true));
  changeProvider();
}
