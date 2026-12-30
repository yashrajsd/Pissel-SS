import { bindSpeech } from "../components/speech.js";
import { api } from "../services/api.js";
import { escapeHTML as esc, openModal, showToast } from "../components/ui.js";
import { reveal } from "../components/motion.js";

const request = api.notebooks;
const pageSize = 12;
const count = n => n + (n === 1 ? " note" : " notes");
const date = value => new Date(value).toLocaleDateString(undefined, { day:"numeric", month:"short", year:"numeric" });

// A small non-executable Markdown subset. No images, HTML or network links.
export function studyMarkdown(source) {
  const inline = text => esc(text).replace(/`([^`]+)`|\*\*([^*]+)\*\*/g,
    (_, code, strong) => code ? "<code>"+code+"</code>" : "<strong>"+strong+"</strong>");
  let html = "", list = "", code = false;
  function end() { if (list) html += "</"+list+">"; list = ""; }
  const lines = source.split(/\r?\n/);
  const cells = row => row.trim().slice(1,-1).split("|").map(cell=>cell.trim());
  const row = line => /^\s*\|.+\|\s*$/.test(line || "");
  for (let i=0;i<lines.length;i++) {
    const line = lines[i];
    if (!code && row(line) && row(lines[i+1])) {
      const head = cells(line), rule = cells(lines[i+1]);
      if (head.length===rule.length && rule.every(cell=>/^:?-{3,}:?$/.test(cell))) {
        end();
        html += '<div class="study-table"><table><thead><tr>'+head.map(cell=>"<th>"+inline(cell)+"</th>").join("")+"</tr></thead><tbody>";
        i++;
        while(row(lines[i+1])) {
          const values=cells(lines[++i]);
          html += "<tr>"+values.map(value=>"<td>"+inline(value)+"</td>").join("")+"</tr>";
        }
        html+="</tbody></table></div>";
        continue;
      }
    }
    // Only render simple Mermaid chains. Unsupported syntax remains escaped code.
    if (!code && /^\s*```mermaid\s*$/i.test(line)) {
      const direction = lines[i+1]?.trim().match(/^(?:flowchart|graph)\s+(LR|TD|TB)$/);
      const nodes = lines[i+2]?.split("-->").map(node=>node.trim().match(/^\w+\[([^\]]+)\]$/));
      if (direction && nodes?.length>1 && nodes.every(Boolean) && lines[i+3]?.trim()==="```") {
        end();
        const across = direction[1]==="LR";
        html+='<div class="study-flow '+(across?"across":"down")+'">'+nodes.map(n=>"<span>"+esc(n[1])+"</span>").join(across?" &rarr; ":" &darr; ")+"</div>";
        i+=3;
        continue;
      }
    }
    if (/^\s*```/.test(line)) {
      end();
      html += code ? "</code></pre>" : "<pre><code>";
      code = !code;
    } else if (code) html += esc(line)+"\n";
    else {
      const item = line.match(/^\s*([-*+]|\d+[.)])\s+(.+)/);
      if (item) {
        const kind = /^\d/.test(item[1]) ? "ol" : "ul";
        if (kind !== list) { end(); list = kind; html += "<"+kind+">"; }
        html += "<li>"+inline(item[2])+"</li>";
        continue;
      }
      end();
      if (/^#{1,6}\s/.test(line)) html += "<h3>"+inline(line.replace(/^#+\s+/, ""))+"</h3>";
      else if (line.trim()) html += "<p>"+inline(line)+"</p>";
    }
  }
  end();
  return html + (code ? "</code></pre>" : "");
}

function bodyText(note) {
  const heading = note.Markdown.match(/^#{1,6}\s+([^\n]+)\n+/);
  return heading && heading[1].trim() === note.Title.trim()
    ? note.Markdown.slice(heading[0].length) : note.Markdown;
}

function noteHTML(note, standalone=false, printing=false) {
  const heading = standalone || !note.Continuation ? "<h2>"+esc(note.Title)+"</h2>" : "";
  const tools = printing ? "" : `<details class="entry-tools">
    <summary aria-label="Actions for ${esc(note.Title)}" title="${date(note.Created)}">&#8943;</summary>
    <div><time>${date(note.Created)}</time>
      <button type="button" class="btn btn-sm" data-read="${esc(note.ID)}">Listen</button>
      <button class="btn btn-sm" data-edit="${esc(note.ID)}">Edit note</button>
      <button class="btn btn-sm" data-pdf="${esc(note.ID)}">Save as PDF</button>
    </div></details>`;
  return `<section class="study-entry">${tools}${heading}${studyMarkdown(bodyText(note))}</section>`;
}

function editor(book, note, onSave, onDelete) {
  const initial = note || book;
  const field = note ? "Markdown" : "Goal";
  openModal({
    title: note ? "Edit note" : book ? "Notebook settings" : "New notebook",
    bodyHTML: `<div class="study-form">
      <label>${note ? "Note title" : "Notebook name"}<input maxlength="${note?150:100}" value="${esc(initial?.Title)}" placeholder="Language models" required></label>
      <label>${note ? "Markdown" : "What do you want to learn?"}
      <textarea rows="${note?13:5}" maxlength="${note?64000:600}" required placeholder="Understand tokenization, attention and how transformers generate text.">${esc(initial?.[field])}</textarea></label>
      ${note ? "" : "<small>Future screenshots are checked against this goal. Unrelated captures are skipped.</small>"}
      ${note ? `<label>Placement<select class="select" name="placement">
        <option value="section">Start a new section</option>
        <option value="continue" ${note.Continuation?"selected":""} ${note.First?"disabled":""}>Continue previous section</option>
      </select></label>` : ""}
      <div role="alert"></div></div>`,
    footerButtons: [
      ...(initial ? [{label:"Delete",className:"btn-danger",onClick:async (close,btn)=>{
        if (!confirm(note ? "Delete this note?" : "Delete this notebook and all its notes?")) return false;
        btn.disabled = true;
        try { await onDelete(); } catch(e) { showToast(e.message,"error"); return false; }
        finally { btn.disabled = false; }
      }}] : []),
      {label: initial ? "Save changes" : "Create notebook",className:"btn-primary",onClick:async (close,btn)=>{
        const form = btn.closest(".modal").querySelector(".study-form");
        const Title = form.querySelector("input").value.trim();
        const text = form.querySelector("textarea").value.trim();
        if (!Title || !text) { form.querySelector("[role=alert]").textContent="Fill in both fields."; return false; }
        btn.disabled=true;
        try { await onSave({...initial, Title, [field]:text, ...(note ? {Continuation:form.querySelector("select").value==="continue"} : {})}); }
        catch(e) { form.querySelector("[role=alert]").textContent=e.message;return false; }
        finally { btn.disabled=false; }
      }},
    ],
  });
  document.querySelector(".study-form input").focus();
}

async function exportBook(book, pdf, single) {
  const parts = ["# "+book.Title+"\n\n"+book.Goal+"\n\n"];
  const print = document.createElement("div");
  print.className = "study-print";
  print.innerHTML = `<h1>${esc(book.Title)}</h1><p>${esc(book.Goal)}</p>`;
  const paper = document.createElement("article");
  paper.className = "study-paper";
  if (single) {
    print.replaceChildren();
    paper.innerHTML = noteHTML(single,true,true);
  }
  print.append(paper);
  for (let offset = 0; !single && offset < book.Count; offset += pageSize) {
    const batch = await request("page?"+new URLSearchParams({id:book.ID,offset}));
    if (batch.book.Updated !== book.Updated) throw Error("Notebook changed. Refresh before exporting.");
    for (const n of batch.notes) {
      if (pdf) paper.insertAdjacentHTML("beforeend",noteHTML(n,false,true));
      else parts.push((n.Continuation ? "" : "## "+n.Title+"\n\n")+bodyText(n)+"\n\n");
    }
  }
  const filename = (single || book).Title.replace(/[\\/:*?"<>|]/g,"-");
  if (pdf) {
    const original = document.title;
    document.body.append(print);
    document.title = filename;
    try { window.print(); } finally { print.remove(); document.title=original; }
  } else {
    const link=document.createElement("a");
    link.href=URL.createObjectURL(new Blob(parts,{type:"text/markdown;charset=utf-8"}));
    link.download=filename+".md";
    link.click();
    setTimeout(()=>URL.revokeObjectURL(link.href),30000);
  }
}

export function renderNotebooks(root, {state,actions}) {
  root.innerHTML = '<section class="study" aria-label="Study notebooks"><p role="status">Opening notebooks…</p></section>';
  const view = root.querySelector(".study");
  let query="", version=0, observer;
  const load = async () => {
    observer?.disconnect();
    const current = ++version;
    try {
      const {books,session} = await request("list");
      const selected = books.find(b=>b.ID===state.bookID) || books.find(b=>b.ID===session.Active) || books[0];
      const data = selected && await request("page?"+new URLSearchParams({id:selected.ID,q:query,offset:0}));
      if (!view.isConnected || current!==version) return;
      const book = data?.book;
      state.bookID = book?.ID;
      const pin = book && session.Active===book.ID;
      const capture = session.Pending;
      const cfg = state.config.explain;
      const shortcut = state.config.study_hotkey || "Ctrl+Shift+A";
      const ask = session.Input === "ask" && cfg?.enabled;
      const subject = session.Input === "ocr" ? "Only extracted text" : ask ? "Your chosen input" : "The selected image";
      const active = books.find(b=>b.ID===session.Active);
      view.innerHTML = `<header class="study-bar"><h1>Notebooks</h1>
        <button class="btn" id="study-new">＋ New notebook</button>
        <button class="btn btn-primary" id="study-capture" ${capture||session.Busy?"disabled":""}>${cfg?.enabled?"Capture note":"Set up AI"}</button>
      </header>
      <div class="study-shortcut">${shortcut.split("+").map(k=>"<kbd>"+esc(k)+"</kbd>").join(" + ")} &nbsp; ${active?"Auto-add to "+esc(active.Title):"Choose a notebook after capture"}</div>
      <div id="study-style"></div>
      ${capture ? `<div class="study-pending">
        <img alt="Selected screenshot" src="/api/notebooks/preview?capture=${encodeURIComponent(capture)}&token=${encodeURIComponent(api.token)}">
        <div><strong>${session.Busy?"Creating study note…":book?"Add to "+esc(book.Title)+"?":"Choose or create a notebook"}</strong>
        <p>${cfg?.enabled?subject + ", your learning goal and relevant summaries go to "+esc(cfg.provider)+".":"Enable Screen Explain to create notes."}</p>
        ${book && cfg?.enabled && !pin ? '<label class="study-remember"><input type="checkbox" id="study-remember"> Auto-add future '+esc(shortcut)+' captures here until exit</label>' : ""}
        ${ask ? '<button class="btn btn-sm" id="study-ocr" title="Send text only" '+(!book||session.Busy?'disabled':'')+'>OCR + AI</button>' : ""}
        <button class="btn btn-primary btn-sm" id="study-generate" ${!book||session.Busy?"disabled":""}>${ask?"AI ? Send image":cfg?.enabled?"Check topic & add":"Set up AI"}</button>
        <button class="btn btn-sm" id="study-discard" ${session.Busy?"disabled":""}>Discard</button></div></div>`:""}
      ${!book ? `<div class="study-empty">
        <div class="study-cover" aria-hidden="true"></div><h2>Start a study notebook</h2>
        <p>Set a learning goal. Turn screenshots from slides, lectures and reading into connected notes.</p>
        <button class="btn btn-primary" id="first-book">Create your first notebook</button></div>` :
      `<div class="study-layout"><aside><h3>Library</h3>
        ${books.map((item,i)=>`<button class="study-item" data-book="${esc(item.ID)}" aria-pressed="${item.ID===book.ID}">
          <span class="study-spine color-${i%4}"></span><span>${esc(item.Title)}<small>${count(item.Count)}${item.ID===session.Active?" · Auto-add":""}</small></span></button>`).join("")}
      </aside><section class="study-feed">
        <div class="study-title"><h2>${esc(book.Title)}</h2><button class="btn btn-sm" id="study-edit">Settings</button></div>
        <p class="study-goal">${esc(book.Goal)}</p>
        <div class="study-tools"><button class="btn btn-sm" id="study-pin">${pin?"Stop auto-add":"Use for shortcut"}</button>
        <button type="button" class="btn btn-sm" id="study-listen" ${book.Count?"":"disabled"}>Listen</button>
        <button class="btn btn-sm" id="study-md">Markdown ↓</button><button class="btn btn-sm" id="study-pdf" title="Choose Save as PDF in the print dialog">Save as PDF</button></div>
        ${book.Count?`<form class="study-search"><input type="search" aria-label="Search titles and summaries" placeholder="Search titles and summaries" value="${esc(query)}"><button class="btn btn-sm">Search</button></form>`:""}
        <article class="study-paper" id="study-document">
          ${data.notes.map(n=>noteHTML(n,Boolean(query))).join("")||`<h2>${query?"No matches":"Ready for your first note"}</h2><p>${query?"Try another keyword.":"Capture a region to check it against this learning goal."}</p>`}
        </article>
        ${data.total>pageSize?`<button class="btn btn-sm" id="study-more">Show more</button>`:""}
      </section></div>`}`;
      view.querySelector("#study-style").textContent = document.querySelector("#note-mode input:checked").parentElement.title;
      reveal(view.querySelector(".study-paper")||view.querySelector(".study-empty"));
      const click=(id,fn)=>view.querySelector("#study-"+id)?.addEventListener("click",async e=>{
        const button=e.currentTarget;button.disabled=true;
        try { await fn(button); } catch(err) { showToast(err.message,"error"); await load(); }
        finally { button.disabled=false; }
      });
      function reset(id) { state.bookID=id; query="";return load(); }
      const edit=(existing,note)=>editor(existing,note,async value=>{
        if(note) await request("edit",{book,note:value});
        else {const saved=await request("book",{book:value});return reset(saved.ID);}
        await load();
      },async ()=>{
        await request(note?"delete-note":"delete-book",{book,note});
        await reset(note?book.ID:null);
      });
      click("new",()=>edit());
      if (capture && session.NewBook && state.newBookCapture !== capture) {
        state.newBookCapture = capture;
        edit();
      }
      view.querySelector("#first-book")?.addEventListener("click",()=>edit());
      click("edit",()=>edit(book));
      const paper=view.querySelector("#study-document");
      const entries=new Map(data?.notes.map(n=>[n.ID,n]));
      bindSpeech(view.querySelector("#study-listen"),()=>({Book:book.ID}),"Listen to notebook");
      function bindEntries() {
        paper?.querySelectorAll("[data-read]:not(.listen-btn)").forEach(button=>{
          bindSpeech(button,()=>{
            const note=entries.get(button.dataset.read);
            button.closest("details").open=false;
            return {Text:note.Title+". "+bodyText(note)};
          });
        });
      }
      bindEntries();
      if (paper) paper.onclick=async event=>{
        const button=event.target.closest("[data-edit],[data-pdf]");
        if (!button) return;
        button.closest("details").open=false;
        const note=entries.get(button.dataset.edit || button.dataset.pdf);
        if (button.dataset.edit) edit(book,note);
        else try { await exportBook(book,true,note); } catch(err) { showToast(err.message,"error"); }
      };
      const more=view.querySelector("#study-more");
      if (more) {
        const append=async ()=>{
          if (more.disabled || !more.isConnected || current!==version) return;
          more.disabled=true;
          observer?.unobserve(more);
          try {
            const batch=await request("page?"+new URLSearchParams({id:book.ID,q:query,offset:entries.size}));
            if (!more.isConnected || current!==version) return;
            if (batch.book.Updated!==book.Updated) return load();
            paper.insertAdjacentHTML("beforeend",batch.notes.map(n=>noteHTML(n,Boolean(query))).join(""));
            for(const n of batch.notes) entries.set(n.ID,n);
            bindEntries();
            if (!batch.notes.length || entries.size>=batch.total) {
              more.remove();
              observer?.disconnect();
            } else observer?.observe(more);
          } catch(err) { showToast(err.message,"error"); }
          finally { more.disabled=false; }
        };
        more.onclick=append;
        observer=new IntersectionObserver(rows=>{
          if (!more.isConnected) observer?.disconnect();
          else if (rows.some(row=>row.isIntersecting)) append();
        },{rootMargin:"450px"});
        observer.observe(more);
      }
      view.querySelectorAll("[data-book]").forEach(el=>el.onclick=()=>reset(el.dataset.book));
      click("capture",async ()=>{
        if(!cfg?.enabled) return actions.showExplainSettings(true);
        const result=await request("capture",{});
        if(result.saved){showToast("Study note added","success");await reset(result.saved);}
        else await load();
      });
      click("discard",async()=>{await request("discard",{capture});await load();});
      async function generate(button,input) {
        if(!cfg?.enabled)return actions.showExplainSettings(true);
        view.querySelectorAll("#study-ocr,#study-generate").forEach(el=>el.disabled=true);
        button.textContent=input==="ocr"?"Reading text…":"Checking topic…";
        view.querySelector("#study-discard").disabled=true;
        if (view.querySelector("#study-remember")?.checked) await request("pin",{book});
        await request("generate",{book,capture,input});showToast("Added to "+book.Title,"success");await reset(book.ID);
      }
      click("generate",button=>generate(button,ask?"image":session.Input));
      click("ocr",button=>generate(button,"ocr"));
      click("pin",async()=>{
        if(!cfg?.enabled)return actions.showExplainSettings(true);
        if(!pin&&!confirm("Automatically send each "+shortcut+" selection, learning goal and relevant summaries to "+cfg.provider+" for "+book.Title+" until you stop auto-add or exit?")) return;
        await request("pin",{book:pin?{}:book});await load();
      });
      click("md",()=>exportBook(book,false));
      click("pdf",()=>exportBook(book,true));
      const search=view.querySelector(".study-search");
      if (search) search.onsubmit=e=>{e.preventDefault();query=search.querySelector("input").value.trim();load();};
    } catch(err) { if(view.isConnected&&current===version)view.textContent=err.message; }
  };
  load();
}
