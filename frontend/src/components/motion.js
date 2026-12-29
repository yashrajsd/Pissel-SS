const ease = "cubic-bezier(.22,1,.36,1)";
const reduced = () => document.body.classList.contains("reduced-motion") ||
  matchMedia("(prefers-reduced-motion: reduce)").matches;

export function reveal(el, duration = 220, delay = 0) {
  if (!el || reduced()) return;
  el.animate([{opacity:0, transform:"translateY(7px)"}, {opacity:1, transform:"translateY(0)"}],
    {duration, delay, easing:ease, fill:"backwards"});
}

function moveFrom(el, rect, duration = 220) {
  if (!el || !rect || reduced()) return;
  const now = el.getBoundingClientRect();
  if (!now.width || !rect.width) return;
  const transform = `translate(${rect.left-now.left}px, ${rect.top-now.top}px) scaleX(${rect.width/now.width})`;
  el.animate([{ transform }, { transform:"none" }], {duration, easing:ease});
}

export function beforeRender(root, state) {
  const changed = root.dataset.page !== state.page;
  const selected = root.dataset.capture !== (state.selectedCaptureId || "");
  const tab = root.dataset.tab !== state.viewerTab;
  const activeRect = document.querySelector(".nav-item.active")?.getBoundingClientRect();
  const tabRect = root.querySelector(".tab-btn.active")?.getBoundingClientRect();
  const oldScroll = root.querySelector(".capture-list")?.scrollTop || 0;
  const open = new Set([...root.querySelectorAll("details[open][id]")].map(d => d.id));
  return () => {
    root.dataset.page = state.page;
    root.dataset.tab = state.viewerTab;
    root.dataset.capture = state.selectedCaptureId || "";
    root.querySelectorAll("details[id]").forEach(d => { if (open.has(d.id)) d.open = true; });
    if (changed) {
      root.parentElement.scrollTop = 0;
      moveFrom(document.querySelector(".nav-item.active"), activeRect);
      [...root.querySelectorAll(".page-enter > *")].slice(0,5).forEach((el,i) => reveal(el,280,45*i));
    } else if (state.page === "viewer") {
      if (tab) {
        moveFrom(root.querySelector(".tab-btn.active"),tabRect);
        root.querySelector(".tab-btn.active")?.focus({ preventScroll:true });
      }
      if (selected || tab) reveal(root.querySelector(".result-content"));
      if (selected) reveal(root.querySelector(".preview-box"));
    } else if (state.page === "dashboard") {
      const list = root.querySelector(".capture-list");
      if (list) list.scrollTop = oldScroll;
      if (selected) {
        root.querySelector(".selected .pick-capture")?.focus({preventScroll:true});
        reveal(root.querySelector(".selected"));
      }
    }
  };
}

// Measure once on either side of layout. Translate displaced rows instead of
// recalculating their heights on every frame.
document.addEventListener("click", event => {
  const summary = event.target.closest("summary");
  if (!summary || reduced() || event.defaultPrevented) return;
  const fold = summary.parentElement;
  event.preventDefault();
  const closing = fold.open;
  const content = [...fold.children].filter(el => el !== summary);
  function layout() {
    const rows = [];
    for (let row = fold.nextElementSibling; row; row = row.nextElementSibling) {
      rows.push([row, row.getBoundingClientRect()]);
    }
    fold.open = !closing;
    for (const [row, rect] of rows) moveFrom(row, rect, closing ? 160 : 240);
    if (!closing) content.forEach(child => reveal(child, 240));
  }
  if (fold.dataset.closing) return;
  if (!closing) return layout();
  fold.dataset.closing = "true";
  const fades = content.map(child => child.animate(
    [{opacity:1, transform:"none"}, {opacity:0, transform:"translateY(-4px)"}],
    {duration:80, easing:"ease-out", fill:"forwards"}
  ));
  // Animation timelines may pause when the desktop window is occluded.
  // Complete the interaction even when no new animation frames are delivered.
  setTimeout(() => {
    if (fold.isConnected) layout();
    fades.forEach(animation => animation.cancel());
    delete fold.dataset.closing;
  }, 80);
});
