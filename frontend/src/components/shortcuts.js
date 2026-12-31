import { escapeHTML } from "./ui.js";

const commands = [
  ["hotkey", "Capture region", "Ctrl+Shift+X"],
  ["explain_hotkey", "Screen Explain", "Ctrl+Shift+Q"],
  ["guide_hotkey", "Pissel Guide", "Ctrl+Shift+Space"],
  ["debug_hotkey", "Debug error", "Ctrl+Alt+Shift+D"],
  ["translate_hotkey", "Smart Screen Translator", "Ctrl+Alt+T"],
  ["study_hotkey", "Add study note", "Ctrl+Shift+A"],
];

export function shortcutSettings(config) {
  return `<section class="card settings-group shortcut-settings">
    <div class="section-heading"><span>Global shortcuts</span>
      <button type="button" class="btn btn-sm" id="shortcut-defaults">Restore defaults</button>
    </div>
    <p class="setting-desc">Type a shortcut or click Record and press the keys. Enable Screen Explain for AI commands. Use Guide in the window where you need help. Exit older tray copies if a shortcut is busy.</p>
    ${commands.map(([field,label,fallback]) => `
      <div class="setting-row">
        <label for="shortcut-${field}" class="setting-title">${label}</label>
        <div class="shortcut-control">
          <input id="shortcut-${field}" name="${field}" class="input" value="${escapeHTML(config[field] || fallback)}"
            spellcheck="false" autocomplete="off" maxlength="60" aria-describedby="shortcut-error">
          <button type="button" class="btn btn-sm" data-record="${field}" aria-label="Record shortcut for ${label}" aria-pressed="false">Record</button>
        </div>
      </div>`).join("")}
    <div id="shortcut-error" role="alert"></div>
  </section>`;
}

const aliases = {control:"ctrl",menu:"alt",super:"win",meta:"win",return:"enter",ins:"insert",del:"delete",prtsc:"printscreen",snapshot:"printscreen"};
function identity(value) {
  const keys = value.toLowerCase().split("+").map(k=>k.trim()).map(k=>aliases[k] || k);
  return [...new Set(keys)].sort().join("+");
}

export function bindShortcuts(form) {
  const error = form.querySelector("#shortcut-error");
  const input = field=>form.elements.namedItem(field);
  function validate() {
    const used = new Map();
    error.textContent = "";
    for (const [field,label] of commands) {
      const el = input(field);
      el.removeAttribute("aria-invalid");
      const key = identity(el.value);
      if (!key || used.has(key)) {
        el.setAttribute("aria-invalid", "true");
        error.textContent = !key ? "Enter a shortcut for "+label+"." : label+" and "+used.get(key)+" need different shortcuts.";
      }
      used.set(key,label);
      const hint = form.querySelector('[data-hint="'+field+'"]');
      if (hint) hint.textContent = el.value.split("+").map(k=>k.trim()).join(" + ");
    }
    return !error.textContent;
  }
  for (const [field] of commands) {
    const box = input(field);
    const button = form.querySelector('[data-record="'+field+'"]');
    const stop = () => {
      button.setAttribute("aria-pressed","false");
      button.textContent = "Record";
    };
    box.addEventListener("input",validate);
    button.onclick = () => {
      if (button.getAttribute("aria-pressed")==="true") {stop();return;}
      button.focus();
      button.setAttribute("aria-pressed","true");
      button.textContent = "Press keys…";
      error.textContent = "";
    };
    button.onblur = stop;
    button.onkeydown = e => {
      if (button.getAttribute("aria-pressed")!=="true") return;
      e.preventDefault();
      e.stopPropagation();
      if (e.key==="Escape") {stop();validate();return;}
      if (e.repeat || ["Shift","Control","Alt","Meta"].includes(e.key)) return;
      const parts = [e.ctrlKey && "Ctrl",e.altKey && "Alt",e.shiftKey && "Shift",e.metaKey && "Win"].filter(Boolean);
      const key = /^Digit[0-9]$/.test(e.code) ? e.code.slice(-1) : e.key===" " ? "Space" : e.key.length===1 ? e.key.toUpperCase() : e.key;
      if (!/^(?:[A-Z0-9]|F(?:[1-9]|1\d|2[0-4])|PrintScreen|Insert|Delete|Space|Enter|Tab)$/.test(key)) {
        error.textContent="Use a letter, digit, function key, Space, Tab, Enter, Insert, Delete or PrintScreen.";
        return;
      }
      if (!parts.length && !/^(F\d+|PrintScreen)$/.test(key)) {
        error.textContent="Hold Ctrl, Alt, Shift or Win with this key. Esc cancels.";
        return;
      }
      box.value = [...parts,key].join("+");
      stop();
      validate();
    };
  }
  form.querySelector("#shortcut-defaults").onclick = () => {
    for (const [field,,fallback] of commands) input(field).value=fallback;
    validate();
  };
  validate();
  return () => {
    if (!validate()) {
      form.querySelector('[aria-invalid="true"]')?.focus();
      return null;
    }
    return Object.fromEntries(commands.map(([field])=>[field,input(field).value.trim()]));
  };
}
