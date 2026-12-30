import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { motion, MotionConfig, useReducedMotion } from "framer-motion";
import { useState } from "react";
import HeroCanvas from "./HeroCanvas";
import Pixel, { Cursor } from "./PixelSprite";

const spring = { type: "spring", stiffness: 340, damping: 28 } as const;
type NavProps = {
  items: { id: string; label: string; icon: string }[];
  page: string;
  count: number;
  navigate: (id: string) => void;
  reduced: boolean;
};
function Shell({ items, page, count, navigate, reduced }: NavProps) {
  const links = items.map(({ id, label, icon }) => (
    <motion.button
      key={id}
      data-nav={id}
      title={label}
      aria-label={label}
      aria-current={page === id ? "page" : undefined}
      whileHover={{ scale: 1.015 }}
      whileTap={{ scale: 0.96 }}
      transition={spring}
      onClick={() => navigate(id)}
    >
      {page === id && <motion.i layoutId="activePage" transition={spring} />}
      <span
        className="tabIcon"
        aria-hidden
        dangerouslySetInnerHTML={{ __html: icon }}
      />
      <span className="tabName">{label}</span>
      {id === "viewer" && count > 0 && <b key={count}>{count}</b>}
    </motion.button>
  ));
  return (
    <MotionConfig reducedMotion={reduced ? "always" : "user"}>
      {links.slice(0, 3)}
      {createPortal(links.slice(3), document.getElementById("tools-list")!)}
    </MotionConfig>
  );
}
type HeroProps = {
  manage: () => void;
  engine: string;
  status: string;
  reduced: boolean;
  choices: { label: string; title: string; run: () => void }[];
  hotkey: string;
};
function Hero({ manage, engine, status, reduced, choices, hotkey }: HeroProps) {
  const still = useReducedMotion() || reduced;
  const [hover, set] = useState(0);
  const busy = status === "processing" || status === "capturing";
  return (
    <MotionConfig reducedMotion={still ? "always" : "never"}>
      <div className="sunrise">
        {!still && <HeroCanvas />}
        <div className="heroArt" aria-hidden>
          <Cursor />
          <span>
            <Pixel name="star" />
          </span>
          <span>
            <Pixel name="star" />
          </span>
        </div>
        <motion.div
          className="heroCopy"
          initial={still ? false : { opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.42, ease: [0.22, 1, 0.36, 1] }}
        >
          <button
            className="engineBadge"
            onClick={manage}
            id="dash-ocr"
            title="Manage OCR engines"
          >
            <i className={"status-dot " + status} />
            {engine} ›
          </button>
          <h1>Screen to text.</h1>
          <p>Select an area to extract text, code or tables.</p>
          <motion.button
            id="dash-capture-btn"
            className="heroAction"
            disabled={busy}
            onClick={choices[0].run}
            whileTap={{ scale: 0.97 }}
            whileHover={{ scale: 1.035 }}
            transition={spring}
          >
            {busy ? (
              <Pixel name="star" />
            ) : (
              <svg aria-hidden viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2">
                <path d="M2 7V2h5m6 0h5v5m0 6v5h-5m-6 0H2v-5" /><circle cx="10" cy="10" r="2" fill="currentColor" stroke="none" />
              </svg>
            )}
            {busy
              ? status === "processing"
                ? "Reading text…"
                : "Selecting…"
              : "Capture region"}
            <kbd>{hotkey.split("+").join(" + ")}</kbd>
          </motion.button>
        </motion.div>
        <div
          className="toolRail"
          role="group"
          aria-label="Workspace actions"
          onMouseLeave={() => set(0)}
          onBlur={() => set(0)}
        >
          {choices.map(({ label, title, run }, i) => (
            <button
              key={label}
              title={title}
              onFocus={() => set(i)}
              onMouseEnter={() => set(i)}
              disabled={busy && i < 4}
              onClick={run}
            >
              {label}
              <span>
                {i === hover && (
                  <motion.i layoutId="railSpot" transition={spring} />
                )}
              </span>
              <b>0{i + 1}</b>
            </button>
          ))}
        </div>
      </div>
    </MotionConfig>
  );
}
const nav = createRoot(document.getElementById("nav-list")!);
export function renderShell(props: NavProps) {
  nav.render(<Shell {...props} />);
}
const host = document.createElement("div");
const root = createRoot(host);
export function renderHero(slot: HTMLElement | null, props: HeroProps) {
  if (slot) slot.append(host);
  root.render(slot ? <Hero {...props} /> : null);
}
