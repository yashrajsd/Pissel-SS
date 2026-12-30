import { api } from "../services/api.js";
import { openModal, showToast, escapeHTML as esc } from "./ui.js";

export function paintUpdates(state) {
  const u = state.updates;
  if (!u) return;
  const panel = document.getElementById("update-panel");
  const banner = document.getElementById("update-ready");
  const ready = u.Phase === "ready";
  const busy = ["checking", "downloading", "installing"].includes(u.Phase);
  const message = {
    idle: "Check for new versions on GitHub",
    checking: "Checking GitHub…",
    downloading: "Downloading v" + u.Latest + " · " + u.Percent + "%",
    ready: "Version " + u.Latest + " is ready",
    installing: "Restarting Pissel…",
    portable: "Automatic updates require the installed Windows app.",
    unavailable: "Update storage is unavailable.",
  }[u.Phase];
  async function change(action) {
    try {
      const status = await api.update(action);
      if (action !== "install" && status?.Phase) {
        state.updates = status;
        paintUpdates(state);
      }
    } catch (err) {
      showToast(err.message, "error");
    }
  }
  function restart() {
    openModal({
      title: "Update to Pissel " + u.Latest + "?",
      bodyHTML:
        "<p>Pissel will close, install the verified update and reopen. Save any current-session captures you want to keep. Notebooks, settings and Screen Memory stay on this PC.</p>",
      footerButtons: [
        {
          label: "Later",
          onClick: () => {
            state.dismissedUpdate = u.Latest;
            banner.hidden = true;
          },
        },
        {
          label: "Restart and update",
          className: "btn-primary",
          onClick: async (close, button) => {
            if (state.noteEditor && !(await state.noteEditor.flush()))
              return false;
            button.disabled = true;
            await change("install");
          },
        },
      ],
    });
  }
  banner.hidden = !ready || !!panel || state.dismissedUpdate === u.Latest;
  banner.textContent = "Pissel " + u.Latest + " is ready · Restart to update";
  banner.onclick = () => {
    restart();
  };
  if (!panel) return;
  const available = !["portable", "unavailable"].includes(u.Phase);
  panel.innerHTML = `<section class="card settings-group"><div class="setting-row">
 <div><div class="setting-title">Pissel v${esc(u.Current)}</div>
 <div class="setting-desc" role="status">${esc(u.Message || message || "")}</div></div>
 ${available ? `<button type="button" class="btn btn-sm" ${busy ? "disabled" : ""}>${ready ? "Restart and update" : "Check for updates"}</button>` : ""}
 </div>${available ? '<label class="update-opt"><input type="checkbox"> Automatically check and download updates</label>' : ""}</section>`;
  if (available) {
    const check = panel.querySelector("input");
    check.checked = u.Automatic;
    check.onchange = () => change(check.checked ? "enable" : "disable");
    panel.querySelector("button").onclick = ready
      ? restart
      : () => change("check");
  }
}
