import { api } from "../services/api.js";
import { icons, showToast } from "../components/ui.js";

export function renderGif(root, { state }) {
  root.innerHTML = `<section class="gif-page page-enter">
 <header class="page-header"><h1 class="page-title">GIF Maker</h1><span id="gif-size"></span></header>
 <div class="gif-stage">
   <div class="gif-empty"><svg width="64" height="58" viewBox="0 0 64 58" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round"><path d="M18 7H7v11m39-11h11v11M7 40v11h11m28 0h11V40"/><path fill="currentColor" stroke-linejoin="round" d="M26 19v20l16-10Z"/></svg>
   <h2>Record a region</h2><p>Drag to select an area. Recording starts after 2 seconds.</p></div>
   <img hidden alt="Looping preview of your recording">
 </div>
 <div class="gif-controls">
 <label>Duration<select class="select" id="gif-duration">${[3, 5, 10, 15].map((n) => `<option value="${n}">${n} seconds</option>`).join("")}</select></label>
 <label>Max side<select class="select" id="gif-limit"><option value="720">720 px</option><option value="1080">1080 px</option></select></label>
 <button class="btn btn-primary" id="gif-record">${icons.capture} Select region</button>
 </div>
 <div class="gif-footer"><span role="status">Press Esc to finish early. Includes the pointer, no audio.</span>
 <button hidden class="quiet-btn" id="gif-discard">Discard</button>
 <button hidden class="btn btn-primary" id="gif-save">${icons.save} Save GIF</button></div>
 </section>`;
  const el = root.querySelector(".gif-page"),
    get = (s) => el.querySelector(s);
  const record = get("#gif-record"),
    save = get("#gif-save"),
    discard = get("#gif-discard"),
    preview = get("img"),
    status = get("[role=status]"),
    duration = get("#gif-duration"),
    size = get("#gif-limit");
  duration.value = state.gifDuration || "5";
  size.value = state.gifLimit || "720";
  let url;
  state.closeGif = () => {
    if (url) URL.revokeObjectURL(url);
    state.closeGif = null;
  };
  async function run(fn) {
    const controls = el.querySelectorAll("button,select");
    controls.forEach((c) => (c.disabled = true));
    try {
      await fn();
    } catch (err) {
      status.textContent = err.message;
      showToast(err.message, "error");
    } finally {
      controls.forEach((c) => (c.disabled = false));
    }
  }
  async function refresh() {
    const clip = await api.gif("preview");
    if (!el.isConnected) return;
    if (url) URL.revokeObjectURL(url);
    url = null;
    preview.removeAttribute("src");
    preview.hidden = save.hidden = discard.hidden = !clip;
    get(".gif-empty").hidden = !!clip;
    get("#gif-size").textContent = "";
    record.innerHTML =
      icons.capture + (clip ? " Record again" : " Select region");
    if (clip) {
      url = URL.createObjectURL(clip);
      preview.src = url;
      await preview.decode();
      get("#gif-size").textContent =
        preview.naturalWidth +
        " × " +
        preview.naturalHeight +
        " · " +
        (clip.size / 1048576).toFixed(2) +
        " MB";
      status.textContent = "Recording again replaces this preview.";
    } else
      status.textContent =
        "Press Esc to finish early. Includes the pointer, no audio.";
  }
  record.onclick = () =>
    run(async () => {
      state.gifDuration = duration.value;
      state.gifLimit = size.value;
      status.textContent = "Select a region · Esc to cancel or finish";
      const r = await api.gif("record", {
        seconds: Number(duration.value),
        limit: Number(size.value),
      });
      if (r.cancelled) {
        status.textContent = "Recording cancelled.";
        return;
      }
      await refresh();
    });
  save.onclick = () =>
    run(async () => {
      const r = await api.gif("save");
      if (!r.cancelled) status.textContent = "GIF saved.";
    });
  discard.onclick = () =>
    run(async () => {
      await api.gif("discard");
      await refresh();
    });
  run(refresh);
}
