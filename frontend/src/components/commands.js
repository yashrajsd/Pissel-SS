import { escapeHTML as esc } from "./ui.js";
import { jellyFrames } from "./character.js";

const commands = [
  ["explain", "Explain", "Ctrl+Shift+Q", "Hello", "What is a pixel?", "A tiny dot of color"],
  ["guide", "Pissel Guide", "Ctrl+Shift+Space", "Hello", "Save as a PDF", "File → Export"],
  ["study", "Study note", "Ctrl+Shift+A", "Study", "Photosynthesis", "Saved to Biology"],
  ["debug", "Debug", "Ctrl+Alt+Shift+D", "Coding", "TypeError: null", "Add a null check"],
  ["translate", "Translate", "Ctrl+Alt+T", "Translate", "Bonjour, monde", "Hello, world"],
  ["gif", "GIF Maker", "", "Design", "Move a window", "Preview GIF"],
];

function scene(id, example, result) {
  const sample = {
    explain: '<span class="scan-lines"><i></i><i></i><i></i></span>',
    guide: '<span class="guide-target">Export ↗</span>',
    study: '<span class="paper-lines"><i></i><i></i></span>',
    debug: '<span class="code-line">user.name</span>',
    translate: '<span class="lang-swap">FR → EN</span>',
    gif: '<span class="gif-window"><i></i></span><span class="rec-dot">● REC</span>',
  }[id];
  return `<span class="cmd-demo" aria-hidden="true">
    <span class="cmd-window"><span class="cmd-source">${example}</span>${sample}</span>
    <span class="cmd-selection"></span>
    <svg class="cmd-pointer" viewBox="0 0 24 28" width="21" height="25"><path d="M2 2v22l6-6 5 9 5-3-5-9h9Z" fill="white" stroke="#231935" stroke-width="1.7" stroke-linejoin="round"/></svg>
    <span class="cmd-result"><span>✦</span>${result}</span>
  </span>`;
}

export function commandGrid(config, status) {
  const busy = status === "processing" || status === "capturing";
  return `<section class="cmd-section" aria-label="Screen commands"><div class="cmd-grid">
    ${commands.map(([id, label, fallback, pose, example, result], i) => {
      const shortcut = fallback && (config[id + "_hotkey"] || fallback);
      const tip = id === "gif" ? "Open GIF Maker" : label + " · " + shortcut;
      const pet = config.character?.hidden ? "" : `<span class="cmd-jelly" aria-hidden="true"><span class="jelly-greeting">${jellyFrames(config.character,pose)}</span></span>`;
      return `<button type="button" data-command="${id}" class="cmd-card" style="--order:${i}" title="${esc(tip)}" ${busy && id!=="gif" ? "disabled" : ""}>
        <span class="cmd-heading">${label}<span aria-hidden="true">↗</span></span>
        <kbd>${shortcut ? esc(shortcut.split("+").join(" + ")) : "Open recorder"}</kbd>
        ${scene(id,example,result)}${pet}
      </button>`;
    }).join("")}
  </div></section>`;
}

