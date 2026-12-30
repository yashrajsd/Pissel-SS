import { escapeHTML } from "./ui.js";
export function showExplainIntro(onSetup, shortcut = "Ctrl+Shift+Q") {
  const dialog = document.createElement("dialog");
  dialog.className = "explain-intro";
  dialog.setAttribute("aria-labelledby", "explain-title");
  dialog.setAttribute("aria-describedby", "explain-description");
  dialog.innerHTML = `
    <form method="dialog">
      <div class="explain-preview" aria-hidden="true">
        <svg viewBox="0 0 380 136" fill="none">
          <defs>
            <linearGradient id="intro-glow" x1="0" y1="0" x2="1" y2="1">
              <stop stop-color="#74f9ec"/><stop offset=".55" stop-color="#ae98ff"/><stop offset="1" stop-color="#ffa1d7"/>
            </linearGradient>
          </defs>
          <rect x="27" y="13" width="210" height="110" rx="14" fill="#191a33" stroke="url(#intro-glow)" stroke-width="2"/>
          <path d="M47 39H216 M47 69H216 M47 99H216" stroke="#ffffff" opacity=".12" stroke-dasharray="3 4"/>
          <path class="intro-chart" pathLength="1" d="M48 95L81 76L110 85L153 48L177 60L211 32" stroke="url(#intro-glow)" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>
          <circle cx="211" cy="32" r="5" fill="#f7beff"/>
          <g class="intro-answer">
            <rect x="172" y="70" width="186" height="58" rx="13" fill="#fafaff" stroke="#d6c8ff"/>
            <path d="M200 82Q202 97 216 99Q202 101 200 116Q198 101 184 99Q198 97 200 82" fill="#7250e8"/>
            <path d="M225 92H338 M225 105H300" stroke="#aaa2df" stroke-width="6" stroke-linecap="round"/>
          </g>
        </svg>
      </div>
      <div class="intro-body">
        <h2 id="explain-title">Turn on Screen Explain?</h2>
        <p id="explain-description">Press ${shortcut.split("+").map(k=>"<kbd>"+escapeHTML(k)+"</kbd>").join(" + ")} and select anything on screen. Get an AI explanation right beside it.</p>
        <p class="intro-privacy">Choose a local model or a cloud provider. Only the area you select with this shortcut goes to that model. You can change this later in Settings.</p>
        <div class="intro-actions">
          <button class="btn" value="skip">Not now</button>
          <button class="btn btn-primary" value="setup" autofocus>Yes, set it up <span aria-hidden="true">&rarr;</span></button>
        </div>
      </div>
    </form>`;
  dialog.addEventListener("submit", event => {
    event.preventDefault();
    dialog.close();
    dialog.remove();
    if (event.submitter?.value === "setup") onSetup();
  }, { once: true });
  dialog.addEventListener("close", () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
}
