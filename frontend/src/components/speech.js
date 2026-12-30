import { api } from "../services/api.js";
import { showToast } from "./ui.js";

const speaker = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 9h4l5-4v14l-5-4H3zM16 8q4 4 0 8m3-11q7 7 0 14"/></svg>';
const stopIcon = '<svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"><rect x="2" y="2" width="10" height="10" rx="2" fill="currentColor"/></svg>';
let active, pending=false;

function clear(session) {
  if (active!==session) return;
  clearTimeout(session.timer);
  session.button.innerHTML=session.original;
  session.button.setAttribute("aria-pressed","false");
  session.floating.remove();
  active=null;
}

async function stop(session) {
  try { await api.speech({Stop:session.id}); clear(session); }
  catch(err) { showToast(err.message,"error"); }
}

async function poll(session) {
  if (active!==session) return;
  try {
    const status=await api.speech();
    if (session!==active) return;
    if (status.ID!==session.id || !status.Active) {
      if (status.ID===session.id && status.Error) showToast(status.Error,"error");
      clear(session);
      return;
    }
    const rect=session.button.getBoundingClientRect();
    session.floating.hidden=rect.height>0 && rect.top>=0 && rect.bottom<=innerHeight;
  } catch(err) {
    if (active!==session) return;
    session.floating.hidden=false;
  }
  session.timer=setTimeout(()=>poll(session),500);
}

export function bindSpeech(button, payload, label="Listen") {
  if (!button) return;
  button.classList.add("listen-btn");
  button.setAttribute("aria-pressed","false");
  button.innerHTML=speaker+" "+label;
  button.onclick=async ()=>{
    if (pending) return;
    if (active?.button===button) return stop(active);
    pending=true;
    button.disabled=true;
    try {
      const {ID}=await api.speech(await payload());
      if (active) clear(active);
      const floating=document.createElement("button");
      floating.className="btn listen-btn speech-stop";
      floating.innerHTML=stopIcon+" Stop reading";
      floating.hidden=true;
      document.body.append(floating);
      const session=active={id:ID,button,original:button.innerHTML,floating};
      floating.onclick=()=>stop(session);
      button.setAttribute("aria-pressed","true");
      button.innerHTML=stopIcon+" Stop";
      poll(session);
    } catch(err) { showToast(err.message,"error"); }
    finally { pending=false; button.disabled=false; }
  };
}

window.addEventListener("pagehide",()=>{
  if (active) api.speech({Stop:active.id}).catch(()=>{});
});

export async function voiceSettings(form, saved) {
  const select=form.elements.speech_voice;
  if (saved) select.add(new Option(saved,saved,true,true));
  const preview=form.querySelector("#voice-preview");
  bindSpeech(preview,()=>({Voice:select.value,Text:"Let's explore your notes together."}),"Preview");
  try {
    const voices=await api.voices();
    select.length=1;
    if (voices.some(v=>v.Name==="Kokoro Bella")) {
      select.options[0].text="Automatic · Kokoro Bella";
      form.querySelector("#voice-info").textContent="Kokoro neural voices read English offline. Other translation languages use installed Windows voices.";
    }
    for (const v of voices) select.add(new Option(v.Name+" ("+v.Language+")",v.Name,false,v.Name===saved));
    if (saved && !voices.some(v=>v.Name===saved)) select.add(new Option(saved+" (unavailable)",saved,true,true));
    preview.disabled=false;
  } catch(err) { form.querySelector("#voice-info").textContent=err.message; }
}
