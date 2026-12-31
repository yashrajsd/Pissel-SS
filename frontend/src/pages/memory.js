import { api } from "../services/api.js";
import { escapeHTML as esc } from "../components/ui.js";

export function renderMemory(root, { state, actions }) {
  root.innerHTML = `<section class="memory-page page-enter">
 <div class="page-header"><h1 class="page-title">Screen Memory</h1><button class="btn btn-sm" id="mem-toggle" hidden>Pause</button></div>
 <div class="mem-start" hidden>
 <h2>Find a screenshot days later</h2>
 <p>Keep future Results screenshots and their text encrypted on this PC under your Windows account. Pause anytime. Search stays local. You can review text before sending it to your AI provider.</p>
 ${state.history.length ? '<label><input type="checkbox"> Include this session’s captures</label>' : ""}
 <button class="btn btn-primary">Enable Screen Memory</button></div>
 <div class="mem-library" hidden>
 <form><input type="search" aria-label="Search memory or ask a question" placeholder="Search by meaning, keyword or date…" maxlength="500" autocomplete="off"><button class="btn" type="submit">Ask AI</button></form>
 <button class="btn btn-sm" id="mem-pinned" type="button" aria-pressed="false">☆ Pinned</button>
 <div class="mem-info"><span></span><details><summary>Privacy & AI</summary>
 <p>Keyword and semantic search run on this PC. Only your question and reviewed text excerpts go to your configured AI provider when you press Send. Screenshots stay local.</p>
 <button class="btn btn-sm" id="mem-clear">Clear archive</button></details></div>
 <article hidden></article><div class="mem-list"></div><button hidden class="btn" id="mem-more">Show more</button>
 </div><p role="status"></p></section>`;
  const page = root.querySelector(".memory-page"),
    get = (s) => page.querySelector(s);
  const start = get(".mem-start"),
    library = get(".mem-library"),
    toggle = get("#mem-toggle"),
    query = get("input[type=search]"),
    status = get("[role=status]"),
    list = get(".mem-list"),
    answer = get("article"),
    more = get("#mem-more");
  let timer, indexTimer,
    request,
    enabled,
    dialog,
    offset = 0,
    askMode = false;
  const life = new AbortController();
  const pinFilter = get("#mem-pinned");
  function paintFilter() {
    pinFilter.setAttribute("aria-pressed", String(!!state.memoryPinned));
    pinFilter.textContent = state.memoryPinned ? "★ Pinned" : "☆ Pinned";
  }
  paintFilter();
  pinFilter.onclick = () => {
    state.memoryPinned = !state.memoryPinned;
    paintFilter();
    load();
  };
  state.closeMemory = () => {
    clearTimeout(indexTimer);
    clearTimeout(timer);
    life.abort();
    request?.abort();
    dialog?.close();
    state.closeMemory = null;
  };
  const send = (body) => api.memory(body, life.signal);
  function fail(e) {
    if (!life.signal.aborted && e.name !== "AbortError")
      status.textContent = e.message;
  }
  function review(out, question, items, signal) {
    out.hidden = false;
    const cfg = state.config.explain;
    if (!cfg?.enabled) {
      out.innerHTML = '<button class="btn">Set up AI provider</button>';
      out.querySelector("button").onclick = () =>
        actions.showExplainSettings(true);
      return;
    }
    out.replaceChildren();
    const label = document.createElement("strong");
    label.textContent = "Review text for " + cfg.provider + " · " + cfg.model;
    const prompt = document.createElement("p");
    prompt.textContent = question;
    out.append(label, prompt);
    const boxes = [];
    items.forEach((item, i) => {
      if (!item.Snippet.trim()) return;
      const box = document.createElement("textarea");
      box.rows = 3;
      box.setAttribute("aria-label", "Source " + (i + 1));
      box.value =
        "[" +
        (i + 1) +
        "] " +
        new Date(item.At).toLocaleString() +
        "\n" +
        item.Snippet;
      box.spellcheck = false;
      boxes.push(box);
      out.append(box);
    });
    if (!boxes.length) {
      out.textContent = "No matching text. Try a different phrase.";
      return;
    }
    const sendButton = document.createElement("button");
    sendButton.className = "btn btn-primary";
    sendButton.textContent = "Send text";
    const msg = document.createElement("small");
    msg.textContent = "Clear an excerpt to exclude it.";
    out.append(sendButton, msg);
    sendButton.onclick = async () => {
      const sources = boxes.map((b) => b.value.trim()).filter(Boolean);
      if (!sources.length) {
        msg.textContent = "Keep at least one excerpt.";
        return;
      }
      sendButton.disabled = true;
      boxes.forEach((b) => (b.readOnly = true));
      msg.textContent = "Getting answer…";
      try {
        const r = await api.memory(
          {
            action: "answer",
            query: question,
            provider: cfg.provider,
            model: cfg.model,
            sources,
          },
          signal,
        );
        if (!signal.aborted && sendButton.isConnected)
          out.textContent = r.answer;
      } catch (err) {
        msg.textContent = err.message;
        sendButton.disabled = false;
        boxes.forEach((b) => (b.readOnly = false));
      }
    };
  }
  async function mutate(body) {
    try {
      await send(body);
      query.value = "";
      await load();
    } catch (e) {
      fail(e);
    }
  }
  function confirmDelete(id) {
    const all = !id;
    dialog = document.createElement("dialog");
    dialog.className = "ask-sheet";
    dialog.innerHTML = `<strong>${all ? "Clear Screen Memory?" : "Delete this memory?"}</strong><p>This permanently removes ${all ? "all archived screenshots" : "the archived screenshot"} and associated text. Current session results and notebooks stay separate.</p><div class="btn-row"><button class="btn">Cancel</button><button class="btn btn-danger">Delete</button></div>`;
    const d = dialog;
    d.onclose = () => d.remove();
    d.querySelector("button").onclick = () => d.close();
    d.querySelector(".btn-danger").onclick = () => {
      d.close();
      mutate(
        all
          ? { action: "clear", id: "confirm-clear" }
          : { action: "delete", id },
      );
    };
    document.body.append(d);
    d.showModal();
  }
  get("#mem-clear").onclick = () => confirmDelete();
  start.querySelector("button").onclick = () =>
    mutate({
      action: "enable",
      import: !!start.querySelector("input")?.checked,
    });
  toggle.onclick = () => mutate({ action: enabled ? "pause" : "enable" });
  async function open(hit) {
    const d = document.createElement("dialog");
    dialog = d;
    d.className = "ask-sheet memory-preview";
    d.innerHTML = `<header><strong>${esc(new Date(hit.At).toLocaleString())}</strong><button class="btn btn-sm">Close</button></header>
 <img alt="Archived screenshot"><p>Loading…</p><div class="btn-row"><button class="btn" disabled>Copy text</button><button class="btn">Delete</button><button class="btn" id="preview-pin"></button></div>
 <form><input aria-label="Question about this capture" placeholder="Ask about this screenshot" maxlength="500" required><button class="btn">Ask AI</button></form><article role="status"></article>`;
    const [close, copy, del, pin] = d.querySelectorAll("button");
    let pinned = !!hit.Pinned;
    function paintPin() {
      pin.textContent = pinned ? "★ Unpin" : "☆ Pin";
      pin.setAttribute("aria-pressed", String(pinned));
    }
    paintPin();
    pin.onclick = async () => {
      pin.disabled = true;
      try {
        await send({ action: "pin", id: hit.ID, pinned: !pinned });
        pinned = !pinned;
        paintPin();
        load();
      } catch (err) { d.querySelector("article").textContent = err.message; }
      finally { pin.disabled = false; }
    };
    close.onclick = () => d.close();
    del.onclick = () => {
      d.close();
      confirmDelete(hit.ID);
    };
    const ctrl = new AbortController();
    d.onclose = () => {
      ctrl.abort();
      d.remove();
    };
    document.body.append(d);
    d.showModal();
    const note = d.querySelector("p"),
      out = d.querySelector("article");
    d.querySelector("form").onsubmit = async (e) => {
      e.preventDefault();
      const question = d.querySelector("input").value;
      out.textContent = "Finding text…";
      try {
        const r = await api.memory(
          {
            action: "ask",
            query: question,
            id: hit.ID,
          },
          ctrl.signal,
        );
        review(out, question, r.items, ctrl.signal);
      } catch (err) {
        out.textContent = err.message;
      }
    };
    try {
      const [r, picture] = await Promise.all(
        ["search", "image"].map((action) =>
          api.memory({ action, id: hit.ID }, ctrl.signal),
        ),
      );
      d.querySelector("img").src = "data:image/png;base64," + picture.image;
      const text = r.items[0]?.Text || "";
      note.textContent = text || "No text detected";
      copy.disabled = !text;
      copy.onclick = async () => {
        try {
          await api.copyText(text);
          copy.textContent = "Copied";
        } catch (e) {
          out.textContent = e.message;
        }
      };
    } catch (e) {
      note.textContent = e.message;
    }
  }
  async function load(ask = false, append = false) {
    clearTimeout(timer);
    request?.abort();
    request = new AbortController();
    const signal = request.signal;
    askMode = ask;
    if (!append) {
      offset = 0;
      list.replaceChildren();
      answer.hidden = true;
    }
    more.hidden = true;
    status.textContent = ask ? "Finding relevant captures…" : "";
    try {
      const r = await api.memory(
        {
          action: ask ? "ask" : "search",
          query: query.value,
          pinnedOnly: !!state.memoryPinned,
          offset,
        },
        signal,
      );
      if (signal.aborted) return;
      enabled = r.enabled;
      start.hidden = enabled || r.count > 0;
      toggle.hidden = library.hidden = !start.hidden;
      toggle.textContent = enabled ? "Pause saving" : "Resume saving";
      get(".mem-info span").textContent =
        (enabled ? "On this PC" : "Saving paused") + " · " + r.count + " saved" +
        (r.indexed < r.count ? " · Indexing in background" : "");
      clearTimeout(indexTimer);
      if (r.indexed < r.count) {
        const poll = async () => {
          try {
            const progress = await send({ action: "status" });
            if (life.signal.aborted) return;
            if (progress.indexed >= r.count) {
              get(".mem-info span").textContent =
                (enabled ? "On this PC" : "Saving paused") + " · " + r.count + " saved";
            } else indexTimer = setTimeout(poll, 3000);
          } catch (_) { /* Retry on the next search. */ }
        };
        indexTimer = setTimeout(poll, 3000);
      }

      status.textContent =
        !r.items.length && start.hidden
          ? r.count
            ? "No matches. Try a shorter phrase."
            : "Your next capture will appear here."
          : "";
      if (ask && r.items.length) review(answer, query.value, r.items, signal);
      else if (ask) status.textContent = "No relevant captures found. Try a different question.";
      r.items.forEach((hit, i) => {
        const row = document.createElement("button");
        const lines = hit.Snippet.trim().split(/\s*\n\s*/);
        row.innerHTML = `<span><strong>${hit.Pinned ? "★ " : ""}${ask ? "[" + (i + 1) + "] " : ""}${esc(lines[0] || "Screenshot")}</strong><small>${esc(lines.slice(1, 4).join(" "))}</small></span><time>${esc(new Date(hit.At).toLocaleString())}</time>`;
        row.onclick = () => open(hit);
        list.append(row);
      });
      offset += r.items.length;
      more.hidden = ask || offset >= r.total;
    } catch (e) {
      fail(e);
    }
  }
  query.oninput = () => {
    request?.abort();
    clearTimeout(timer);
    timer = setTimeout(() => load(), 180);
  };
  get("form").onsubmit = (e) => {
    e.preventDefault();
    if (!query.value.trim()) {
      query.focus();
      return;
    }
    load(true);
  };
  more.onclick = () => load(false, true);
  document.addEventListener(
    "memory-added",
    () => {
      if (!askMode && !dialog?.open) load();
    },
    { signal: life.signal },
  );
  load().then(() => {
    if (!library.hidden) query.focus();
  });
}
