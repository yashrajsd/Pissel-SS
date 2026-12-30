import { bindSpeech } from "../components/speech.js";
import { selectDestination } from "./route.js";
import { api } from "../services/api.js";
import { escapeHTML, openModal, showToast } from "./ui.js";

export async function startDebug(state, actions, capture) {
  const cfg = state.config.explain;
  if (!cfg?.enabled) {
    openModal({
      title: "Set up Debug mode",
      bodyHTML: `<p>Debug uses your Screen Explain model to read an error, suggest a fix and prepare a prompt for your coding assistant.</p>
        <p>Choose a vision provider and save your settings. Then select only the error or stack trace, excluding credentials.</p>`,
      footerButtons: [{ label: "Set up Screen Explain", className: "btn-primary", onClick: close => {
        close();
        actions.showExplainSettings(true);
        return false;
      }}],
    });
    return;
  }
  if (!capture) {
    try {
      await api.startDebug();
    } catch (err) {
      showToast(err.message, "error");
    }
    return;
  }

  const pref = state.config.capture_input || "ask";
  function review(input) {
    const ocr = input === "ocr";
    const controller = new AbortController();
    const label = ocr ? "Send text" : "Analyze error";
    openModal({
      title: ocr ? "Review OCR text" : "Debug this capture?",
      bodyHTML: `<div class="debug-review">
        ${ocr ? '<textarea aria-label="Edit extracted text" maxlength="256000" spellcheck="false"></textarea>' :
          `<img src="${escapeHTML(api.imageURL(capture.id))}" alt="Image to analyze">`}
        <p>Send ${ocr ? "only this text" : "this image"} to <strong>${escapeHTML(cfg.provider)} &middot; ${escapeHTML(cfg.model)}</strong>? Remove secrets first.</p>
        <div role="status"></div></div>`,
      onClose: () => controller.abort(),
      footerButtons: [{ label, className:"btn-primary", onClick:async (close,button)=>{
        const status = document.querySelector(".debug-review [role=status]");
        const editor = document.querySelector(".debug-review textarea");
        if (ocr && !editor.value.trim()) {status.textContent="Enter the error text first.";return false;}
        button.disabled=true;
        if (editor) editor.readOnly=true;
        status.textContent="Analyzing...";
        try {
          const result=await api.debugCapture(capture.id,{...cfg,input,text:editor?.value},controller.signal);
          if (!controller.signal.aborted && button.isConnected) {
            close();
            showDiagnosis(result,actions,state);
          }
        } catch(err) {
          if (!controller.signal.aborted) {
            status.textContent=err.message;
            button.disabled=false;
            if(editor) editor.readOnly=false;
          }
        }
        return false;
      }}],
    });
    if (ocr) {
      const editor=document.querySelector(".debug-review textarea");
      editor.value=capture.plain_text || "";
      editor.focus();
    }
  }
  if (pref==="image" || pref==="ocr") return review(pref);
  openModal({
    title:"Debug capture",
    bodyHTML:"<p>Review extracted text or use the screenshot for visual context.</p>",
    footerButtons:[{label:"OCR + AI",onClick:()=>review("ocr")},{label:"AI",onClick:()=>review("image")}],
  });
}

function showDiagnosis({ report, prompt }, actions, state) {
  openModal({
    title: "Debug mode",
    bodyHTML: `<div class="debug-result">
      <div class="tabs" aria-label="Debug output">
        <button type="button" class="tab-btn active" aria-pressed="true">Diagnosis</button>
        <button type="button" class="tab-btn" aria-pressed="false">Fix prompt</button>
        <button type="button" class="btn btn-sm" id="listen-debug">Listen</button>
      </div>
      <pre></pre>
      <textarea aria-label="Edit the prompt before copying" spellcheck="false" hidden></textarea>
      <div class="chat-handoff" hidden>
        <div><button class="target-btn" type="button" aria-haspopup="dialog">Choose session</button>
        <button class="btn btn-primary" type="button" disabled>Send prompt</button></div>
        <p class="setting-desc">Sends to the visible chat in this window. Review the prompt first. Your agent may start editing code.</p>
        <div role="status"></div>
      </div>
    </div>`,
    footerButtons: [
      { label: "Copy report", onClick: () => {
        actions.copyText(report, "Diagnosis copied");
        return false;
      }},
      { label: "Copy prompt", className: "btn-primary", onClick: () => {
        actions.copyText(editor.value, "Fix prompt copied");
        return false;
      }},
    ],
  });
  const root = document.querySelector(".debug-result");
  const output = root.querySelector("pre");
  const editor = root.querySelector("textarea");
  bindSpeech(root.querySelector("#listen-debug"),()=>({Text:editor.hidden ? report : editor.value}));
  // Model output is untrusted. Style only the known headings using text nodes.
  const heading = /^(?:\*\*)?(Evidence|Likely root cause|Suggested fix|Verification):?(?:\*\*)?$/i;
  report.split("\n").forEach((line, index) => {
    if (index) output.append("\n");
    const match = line.trim().match(heading);
    if (match) {
      const label = document.createElement("strong");
      label.textContent = match[1];
      output.append(label);
    } else output.append(line);
  });
  editor.value = prompt;
  const handoff = root.querySelector(".chat-handoff");
  const pick = handoff.querySelector(".target-btn");
  const send = handoff.querySelector(".btn-primary");
  const status = handoff.querySelector("[role=status]");
  let target, busy = false, submitted = "";
  function refresh() {
    pick.textContent = target ? target.assistant + " / " + target.title : "Choose session";
    pick.title = pick.textContent;
    const duplicate = submitted === target?.id + "\n" + editor.value;
    pick.disabled = busy;
    editor.readOnly = busy;
    send.disabled = busy || !target || !editor.value.trim() || duplicate;
    send.textContent = busy ? "Sending..." : duplicate ? "Submitted" : "Send prompt";
  }
  editor.addEventListener("input", () => { status.textContent = ""; refresh(); });
  pick.onclick = () => selectDestination(state, () => {
    target = state.destination;
    status.textContent = "";
    refresh();
    document.querySelector(".viewer-route")?.dispatchEvent(new Event("destination-change"));
  }, true);
  api.selectedChat().then(item => {
    if (item?.assistant && !target) { target = item; refresh(); }
  }).catch(() => { status.textContent = "Choose the assistant window again."; });
  send.onclick = async () => {
    if (!target || busy || send.disabled) return;
    busy = true;
    refresh();
    status.textContent = "Checking the selected chat...";
    try {
      await api.sendDebug(target, editor.value);
      submitted = target.id + "\n" + editor.value;
      status.textContent = "Submitted to " + target.assistant + ". Check the chat for its response.";
    } catch (err) {
      status.textContent = err.message;
    } finally {
      busy = false;
      refresh();
    }
  };
  const buttons = root.querySelectorAll(".tab-btn");
  buttons.forEach((button, index) => button.onclick = () => {
    buttons.forEach(item => {
      item.classList.toggle("active", item === button);
      item.setAttribute("aria-pressed", String(item === button));
    });
    output.hidden = index === 1;
    editor.hidden = index === 0;
    handoff.hidden = editor.hidden;
  });
}
