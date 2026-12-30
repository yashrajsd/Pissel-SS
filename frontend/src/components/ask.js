import { api } from "../services/api.js";
import { escapeHTML as esc } from "./ui.js";
import { bindSpeech } from "./speech.js";

const textOf = (c) => (c.plain_text || c.markdown || "").trim();
function suggestions(text, multiple) {
  if (multiple)
    return [
      [
        "Compare",
        "Compare these sources. Highlight differences and contradictions.",
      ],
      [
        "Combine",
        "Combine these sources into one concise brief without repetition.",
      ],
    ];
  if (/exception|traceback|failed|error:|undefined/i.test(text))
    return [
      ["Find the cause", "What caused this error and how do I verify the fix?"],
    ];
  if (/dear |regards|thanks|please |\?\s*$/im.test(text))
    return [
      [
        "Draft reply",
        "Write a brief friendly reply without inventing commitments.",
      ],
    ];
  return [
    ["Explain", "Explain this simply with one example."],
    ["Summarize", "Give me the three most important points."],
  ];
}

export function askCapture(state, actions, cap) {
  const cfg = state.config.explain;
  if (!cfg?.enabled) return actions.showExplainSettings(true);
  const pref = state.config.capture_input || "ask";
  let mode = pref === "ask" ? (textOf(cap) ? "ocr" : "image") : pref;
  const selected = new Map([[cap.id, textOf(cap)]]);
  const dialog = document.createElement("dialog");
  dialog.className = "ask-sheet";
  dialog.setAttribute("aria-label", "Ask Pissel");
  dialog.innerHTML = `
 <header><strong>Ask Pissel</strong><button class="quiet-btn" aria-label="Close">Esc</button></header>
 <form>
 <fieldset>
 <div class="ask-line"><select class="select" aria-label="Send as" ${pref === "ask" ? "" : "disabled"}><option value="ocr">Text only</option><option value="image">Original image</option></select>
 <select class="select" aria-label="Add another capture"></select></div>
 <div class="ask-sources"></div>
 <div class="ask-line prompts"></div>
 <textarea class="question" rows="2" maxlength="2000" placeholder="What would you like to know?" aria-label="Question" autofocus></textarea>
 <div class="ask-line"><small>Send to ${esc(cfg.provider)} · ${esc(cfg.model)}</small><button class="btn btn-primary" type="submit">Ask</button></div>
 </fieldset>
 <p role="status"></p>
 </form>
 <section hidden><div class="ask-line"><strong>Answer</strong><button class="btn btn-sm">Copy</button><button class="btn btn-sm">Listen</button></div><div class="answer"></div></section>`;
  const find = (s) => dialog.querySelector(s);
  const [input, add] = dialog.querySelectorAll("select");
  const question = find(".question"),
    status = find("[role=status]"),
    result = find("section"),
    sources = find(".ask-sources");
  const controller = new AbortController();
  input.value = mode;
  function render() {
    result.hidden = true;
    status.textContent = "";
    const image = mode === "image";
    sources.replaceChildren();
    if (image)
      sources.innerHTML = `<img alt="Selected capture" src="${esc(api.imageURL(cap.id))}">`;
    else
      for (const [id, text] of selected) {
        const item = document.createElement("div");
        item.innerHTML = `<div class="ask-line"><small>Source ${sources.children.length + 1}</small>${id !== cap.id ? '<button type="button" class="quiet-btn">Remove</button>' : ""}</div><textarea rows="3" aria-label="Edit source ${sources.children.length + 1}" placeholder="No text detected. Type or paste text here."></textarea>`;
        const edit = item.querySelector("textarea");
        edit.value = text;
        edit.oninput = () => {
          selected.set(id, edit.value);
          result.hidden = true;
        };
        if (id !== cap.id)
          item.querySelector("button").onclick = () => {
            selected.delete(id);
            render();
          };
        sources.append(item);
      }
    add.replaceChildren(new Option("+ Add capture", ""));
    for (const c of state.history)
      if (!selected.has(c.id) && textOf(c))
        add.add(new Option(textOf(c).slice(0, 65), c.id));
    add.hidden = image || selected.size >= 5 || add.length === 1;
    const prompts = find(".prompts");
    prompts.replaceChildren();
    for (const [label, task] of [
      ...suggestions(image ? "" : textOf(cap), !image && selected.size > 1),
      [
        "Make checklist",
        "Turn this into an actionable checklist. Include owners and deadlines only if stated.",
      ],
    ]) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "btn btn-sm";
      b.textContent = label;
      b.onclick = () => {
        question.value = task;
        question.focus();
        question.select();
      };
      prompts.append(b);
    }
  }
  input.onchange = () => {
    mode = input.value;
    render();
  };
  add.onchange = () => {
    const c = state.history.find((c) => c.id === add.value);
    if (c) {
      selected.set(c.id, textOf(c));
      render();
      sources.scrollTop = sources.scrollHeight;
    }
  };
  const [copy, listen] = result.querySelectorAll("button");
  const answer = find(".answer");
  copy.onclick = async () => {
    try {
      await api.copyText(answer.textContent);
      copy.textContent="Copied";
      setTimeout(()=>copy.textContent="Copy",1500);
    } catch (err) {
      status.textContent=err.message;
    }
  };
  bindSpeech(listen, () => ({ Text: answer.textContent }));
  question.onkeydown = (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      find("form").requestSubmit();
    }
  };
  find("form").onsubmit = async (e) => {
    e.preventDefault();
    const fields = find("fieldset");
    if (fields.disabled) return;
    if (!question.value.trim()) {
      question.focus();
      status.textContent = "Enter a question or choose a suggestion.";
      return;
    }
    fields.disabled = true;
    result.hidden = true;
    status.textContent = "Thinking…";
    try {
      const data = await api.askCapture(
        cap.id,
        {
          provider: cfg.provider,
          model: cfg.model,
          input: mode,
          question: question.value,
          sources: mode === "ocr" ? Array.from(selected.values()) : [],
        },
        controller.signal,
      );
      if (!dialog.open) return;
      status.textContent = "";
      answer.textContent = data.answer;
      result.hidden = false;
      result.scrollIntoView({ block: "nearest" });
    } catch (err) {
      status.textContent = err.message;
    } finally {
      fields.disabled = false;
    }
  };
  find("header button").onclick = () => dialog.close();
  dialog.onclose = () => {
    controller.abort();
    dialog.remove();
  };
  render();
  document.body.append(dialog);
  dialog.showModal();
}
