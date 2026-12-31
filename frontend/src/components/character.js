import { api } from "../services/api.js";

const palette = { Rose:"ff6386", Peach:"ff9944", Lemon:"f7c94e", Mint:"68d5b5", Sky:"68baff", Iris:"9676ff" };
const reactions = {
  Hello:["general","curious"], Coding:["code","focused"], Study:["study","thinking"],
  Translate:["language","happy"], Design:["creative","curious"], Error:["general","concerned"]
};

function source(style={}, scene="Hello") {
  const [topic,mood]=reactions[scene];
  const {color="ff6386",eyes="mono",feature="nub"}=style;
  return "/api/character.png?"+new URLSearchParams({token:api.token,color,eyes,feature,topic,mood});
}

export function showCharacter(style={}) {
  const img=document.querySelector("#dock-jelly");
  if (!img) return;
  img.hidden=!!style.hidden;
  if (!img.hidden && img.getAttribute("src")!==source(style)) img.src=source(style);
}

export function characterMenu(style={}) {
  const color=/^[0-9a-f]{6}$/i.test(style.color) ? style.color : palette.Rose;
  const choices=(name,title,items,fallback)=>`
    <fieldset><legend>${title}</legend><div class="jelly-choices">
      ${Object.entries(items).map(([value,label])=>`<label><input type="radio" name="jelly_${name}" value="${value}" ${(style[name]||fallback)===value?"checked":""}><span>${label}</span></label>`).join("")}
    </div></fieldset>`;
  return `<details class="card settings-group jelly-settings">
    <summary><img alt="" width="40" height="40" src="${source(style)}"><span>Character customization</span></summary>
    <div class="jelly-layout">
      <div class="jelly-stage">
        <img class="jelly-float" width="152" height="152" alt="Jelly character preview" src="${source(style)}">
        <select class="select" name="jelly_scene" aria-label="Preview reaction">
          ${Object.keys(reactions).map(label=>`<option>${label}</option>`).join("")}
        </select>
      </div>
      <div class="jelly-controls">
        <label class="jelly-enable">Show companion <span class="switch"><input type="checkbox" name="jelly_visible" ${style.hidden?"":"checked"}><span class="switch-track"></span></span></label>
        <fieldset><legend>Color</legend><div class="jelly-palette">
          ${Object.entries(palette).map(([label,hex])=>`<button type="button" aria-label="${label}" title="${label}" data-tint="${hex}" style="background:#${hex}"></button>`).join("")}
          <input type="color" aria-label="Custom color" name="jelly_color" value="#${color}">
        </div></fieldset>
        ${choices("eyes","Eyes",{mono:"One",pair:"Two",sparkle:"Sparkle"},"mono")}
        ${choices("feature","Head",{nub:"Curl",sprout:"Sprout",ears:"Ears",smooth:"Smooth"},"nub")}
      </div>
    </div>
    <p class="setting-desc">Try a reaction in the preview. During AI tasks, Jelly picks its own expression and accessory.</p>
  </details>`;
}

export function bindCharacter(form) {
  const f=form.elements, menu=form.querySelector(".jelly-settings");
  const read=()=>({color:f.jelly_color.value.slice(1),eyes:f.jelly_eyes.value,feature:f.jelly_feature.value,hidden:!f.jelly_visible.checked});
  const update=()=>{
    const style=read();
    menu.querySelector(".jelly-stage img").src=source(style,f.jelly_scene.value);
    menu.querySelector("summary img").src=source(style);
    for(const b of menu.querySelectorAll("[data-tint]")) b.setAttribute("aria-pressed",String(b.dataset.tint===style.color));
  };
  for(const b of menu.querySelectorAll("[data-tint]")) b.onclick=()=>{f.jelly_color.value="#"+b.dataset.tint;update();};
  menu.addEventListener("change",update);
  update();
  return read;
}
