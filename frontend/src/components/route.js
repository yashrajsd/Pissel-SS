import { api } from "../services/api.js";
import { icons, escapeHTML, showToast } from "./ui.js";

const clipboard = { title: "AI clipboard", action: "Copy context", kind: "context" };
const formats = [clipboard, ...["Markdown", "Plain text", "JSON"].map((title, i) => ({
  title, action: "Copy", kind: ["markdown", "text", "json"][i],
}))];
const windowsIcon = '<svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2" y="3" width="16" height="14" rx="3"/><path d="M2 7H18"/></svg>';

function selectDestination(state, update) {
  const dialog = document.createElement("dialog");
  dialog.className = "destination-picker";
  dialog.setAttribute("aria-label", "Choose destination");
  dialog.innerHTML = `
    <div class="picker-head"><input type="search" placeholder="Find a window or format" aria-label="Search destinations" autofocus><button class="btn btn-sm" type="button">Esc</button></div>
    <div class="picker-options"></div>
    <footer>Window actions copy the context and switch apps. Paste when ready.</footer>`;
  document.body.append(dialog);
  const search = dialog.querySelector("input");
  const list = dialog.querySelector(".picker-options");
  let windows = [], message = "Finding open windows…";
  function paint() {
    const query = search.value.trim().toLowerCase();
    list.replaceChildren();
    for (const [name, group] of [["Clipboard", formats], ["Open windows", windows]]) {
      const matches = group.filter(item => item.title.toLowerCase().includes(query));
      if (name === "Clipboard" && !matches.length) continue;
      const heading = document.createElement("h3");
      heading.textContent = name;
      list.append(heading);
      for (const item of matches) {
        const button = document.createElement("button");
        button.type = "button";
        const active = item.kind === state.destination?.kind && item.id === state.destination?.id;
        button.innerHTML = `${item.id ? windowsIcon : icons.copy}<span>${escapeHTML(item.title)}</span>${active ? icons.check : ""}`;
        button.addEventListener("click", () => {
          state.destination = item;
          update();
          dialog.close();
        });
        list.append(button);
      }
      if (!matches.length) {
        const empty = document.createElement("p");
        empty.textContent = message || "No matching windows";
        list.append(empty);
      }
    }
  }
  search.addEventListener("input", paint);
  dialog.querySelector("button").onclick = () => dialog.close();
  dialog.addEventListener("keydown", e => {
    const options = [...list.querySelectorAll("button")];
    if (e.key === "Enter" && e.target === search) options[0]?.click();
    if (["ArrowDown", "ArrowUp"].includes(e.key)) {
      e.preventDefault();
      const next = options.indexOf(e.target) + (e.key === "ArrowDown" ? 1 : -1);
      (options[next] || search).focus();
    }
  });
  dialog.addEventListener("close", () => dialog.remove(), { once: true });
  paint();
  dialog.showModal();
  api.destinations().then(items => {
    windows = items.filter(item => item.title !== document.title).map(item => ({ ...item, kind: "window", action: "Copy & switch" }));
    message = "";
  }).catch(() => { message = "Could not list windows. Reopen to retry."; }).finally(() => {
    if (dialog.open && document.activeElement === search) paint();
    else if (dialog.open) {
      const current = [...list.children].indexOf(document.activeElement);
      paint();
      list.children[current]?.focus();
    }
  });
}

export function bindRoute(container, state, capture) {
  const row = container.querySelector(".route");
  state.destination ||= clipboard;
  row.innerHTML = `<span class="route-label">Destination</span>
    <button class="target-btn" type="button" aria-haspopup="dialog"></button>
    <button type="button" class="btn route-action"></button>`;
  const pick = row.querySelector(".target-btn");
  const send = row.querySelector(".route-action");
  function update() {
    const item = state.destination;
    pick.innerHTML = `${item.id ? windowsIcon : icons.copy}<span>${escapeHTML(item.title)}</span><svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.5"><path d="m2 4 4 4 4-4"/></svg>`;
    pick.title = "Choose destination · " + item.title;
    send.textContent = item.action;
    send.disabled = !capture || state.routing;
    send.title = capture ? item.id ? "Copy for AI, then switch to this window" : "Copy the selected capture" : "Capture a region first";
  }
  update();
  pick.onclick = () => selectDestination(state, update);
  send.onclick = async () => {
    if (!capture || state.routing) return;
    const item = state.destination;
    state.routing = true;
    send.disabled = pick.disabled = true;
    send.textContent = "Copying…";
    let copied = false;
    try {
      if (item.kind === "window" || item.kind === "context") await api.sendToAI(capture.id);
      else await api.copyCapture(capture.id, item.kind);
      copied = true;
      if (item.id) {
        send.textContent = "Switching…";
        await api.activate(item.id);
      }
      showToast(item.id ? "Context copied · Press Ctrl+V to paste" : item.title + " copied", "success");
    } catch (err) {
      showToast((copied ? "Copied. " : "") + err.message, "error");
    } finally {
      state.routing = false;
      pick.disabled = false;
      update();
      const current = container.querySelector(".route-action");
      if (current && current !== send) current.disabled = !state.history.length;
    }
  };
}
