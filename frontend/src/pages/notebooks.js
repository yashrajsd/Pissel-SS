import {loadEditor,richHTML,openDocument} from "../components/notebook-editor.js";
import { bindSpeech } from "../components/speech.js";
import { api } from "../services/api.js";
import { escapeHTML as esc, openModal, showToast, icons } from "../components/ui.js";
import { reveal } from "../components/motion.js";

const request = api.notebooks;
const pageSize = 12;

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
  if(note.LocalOnly||note.Inline)return note.Markdown;
  const heading = note.Markdown.match(/^#{1,6}\s+([^\n]+)\n+/);
  return heading && heading[1].trim() === note.Title.trim()
    ? note.Markdown.slice(heading[0].length) : note.Markdown;
}

function noteHTML(note, standalone=false, printing=false) {
  const heading = !note.Inline && (standalone || !note.Continuation) ? "<h2>"+esc(note.Title)+"</h2>" : "";
  const tools = printing ? "" : `<details class="entry-tools">
    <summary aria-label="Actions for ${esc(note.Title)}" title="${date(note.Created)}">&#8943;</summary>
    <div><time>${date(note.Created)}</time>
      <button type="button" class="btn btn-sm" data-read="${esc(note.ID)}">Listen</button>
      <button class="btn btn-sm" data-edit="${esc(note.ID)}">Edit on page</button>
      <button class="btn btn-sm" data-source="${esc(note.ID)}">Source & settings</button>
      <button class="btn btn-sm" data-pdf="${esc(note.ID)}">Save as PDF</button>
    </div></details>`;
  const local = note.LocalOnly;
  const sameTitle = local && note.Markdown.split(/\r?\n/,1)[0].trim().startsWith(note.Title);
  const stamp = printing || note.Continuation ? "" : `<div class="entry-stamp">${date(note.Created)}${local?'<span>OCR only</span>':""}</div>`;
  const content = note.Formatted && !note.Markdown.includes("```mermaid") ? richHTML(bodyText(note)) : local && !note.Formatted ? '<div class="local-text">'+esc(note.Markdown)+'</div>' : studyMarkdown(bodyText(note));
  return `<section class="study-entry" data-entry="${esc(note.ID)}">${tools}${stamp}<div class="entry-body" ${printing?"":'tabindex="0" title="Click to edit"'}>${sameTitle?"":heading}${content}</div></section>`;
}

function editor(book, note, onSave, onDelete) {
  const initial = note || book;
  const field = note ? "Markdown" : "Goal";
  openModal({
    title: note ? "Edit note" : book ? "Notebook settings" : "New notebook",
    bodyHTML: `<div class="study-form">
      <label>${note ? "Note title" : "Notebook name"}<input maxlength="${note?150:100}" value="${esc(initial?.Title)}" placeholder="Language models" required></label>
      <label>${note ? note.LocalOnly&&!note.Formatted?"OCR text":"Markdown" : "What do you want to learn?"}
      <textarea rows="${note?13:5}" maxlength="${note?64000:600}" required placeholder="Understand tokenization, attention and how transformers generate text.">${esc(initial?.[field])}</textarea></label>
      ${note ? "" : "<small>AI notes follow this goal. OCR-only notes save the original text locally.</small>"}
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
      else parts.push((n.Inline || n.Continuation || (n.LocalOnly && n.Markdown.startsWith(n.Title)) ? "" : "## "+n.Title+"\n\n")+bodyText(n)+"\n\n");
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
  let libraryQuery="", version=0;
  const load = async () => {
    if(state.noteEditor && !await state.noteEditor.leave())return;
    const current = ++version;
    try {
      const {books,session} = await request("list");
      const selected = books.find(b=>b.ID===state.bookID);
      if(selected) await loadEditor();
      const data = selected && await request("page?"+new URLSearchParams({id:selected.ID,offset:0}));
      if (!view.isConnected || current!==version) return;
      while(data && data.notes.length<data.total){
        const batch=await request("page?"+new URLSearchParams({id:selected.ID,offset:data.notes.length}));
        if(!view.isConnected||current!==version)return;
        if(batch.book.Updated!==data.book.Updated)return load();
        if(!batch.notes.length)throw Error("Could not load all notebook pages.");
        data.notes.push(...batch.notes);
      }
      const book = data?.book;
      state.bookID = book?.ID;
      const pin = book && session.Active===book.ID;
      const capture = session.Pending;
      const cfg = state.config.explain;
      const shortcut = state.config.study_hotkey || "Ctrl+Shift+A";
      const ask = session.Input === "ask" && cfg?.enabled;
      const canAI = cfg?.enabled && session.Input !== "local";
      const disabled = !book||session.Busy?"disabled":"";
      async function reset(id) {
        if(state.noteEditor&&!await state.noteEditor.leave())return;
        state.bookID=id; root.parentElement.scrollTop=0;return load();
      }
      const create=()=>editor(null,null,async value=>{
        const saved=await request("book",{book:value});
        return reset(saved.ID);
      });
      if(!book){
        view.innerHTML=`<div class="library-index">
        <header class="study-bar"><h1>Notebooks</h1>
        <button class="btn btn-primary" id="study-new">＋ New notebook</button></header>
        <label class="library-search"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/></svg>
        <input type="search" aria-label="Search notebooks" placeholder="Search notebooks" value="${esc(libraryQuery)}"></label>
        ${capture?`<div class="choose-target">Select a notebook for this capture <button class="btn btn-sm" id="cancel-pending">Discard</button></div>`:""}
        <div class="library-head"><span>Notebook</span><span>Last updated</span></div>
        <div class="library-rows"></div></div>`;
        view.querySelector("#study-new").onclick=create;
        view.querySelector("#cancel-pending")?.addEventListener("click",async()=>{
          try{await request("discard",{capture});await load()}catch(err){showToast(err.message,"error")}
        });
        const input=view.querySelector(".library-search input"),rows=view.querySelector(".library-rows");
        function filter(){
          libraryQuery=input.value;
          const matches=books.filter(item=>item.Title.toLocaleLowerCase().includes(libraryQuery.trim().toLocaleLowerCase()));
          rows.innerHTML=matches.map(item=>`<button class="library-row" data-book="${esc(item.ID)}">
            <svg width="20" height="20" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6" fill="none" aria-hidden="true"><rect x="4" y="3" width="16" height="18" rx="3"/><path d="M9 3v18m3-12h5"/></svg>
            <span>${esc(item.Title)}</span><time datetime="${esc(item.Updated)}" title="${esc(new Date(item.Updated).toLocaleString())}">${date(item.Updated)}</time></button>`).join("")||
            `<p class="library-empty">${books.length?"No notebooks found.":"No notebooks yet."}</p>`;
        }
        input.oninput=filter;
        input.onkeydown=e=>{if(e.key==="Enter")rows.querySelector("button")?.click()};
        rows.onclick=e=>{const row=e.target.closest("[data-book]");if(row)reset(row.dataset.book)};
        filter();
        reveal(view.querySelector(".library-index"));
        if(capture&&session.NewBook&&state.newBookCapture!==capture){state.newBookCapture=capture;create()}
        return;
      }
      view.innerHTML = `<header class="document-bar">
        <button id="study-back">‹ &nbsp; Notebooks</button>
        <button type="button" id="save-state" aria-live="polite" disabled>Saved</button>
        <button class="btn btn-primary btn-sm" id="study-capture" title="${esc(shortcut)}" ${capture||session.Busy?"disabled":""}>${icons.capture} Capture note</button>
      </header>
      ${capture ? `<div class="study-pending">
        <img alt="Selected screenshot" src="/api/notebooks/preview?capture=${encodeURIComponent(capture)}&token=${encodeURIComponent(api.token)}">
        <div><strong>${session.Busy?"Adding note…":book?"Add to "+esc(book.Title)+"?":"Create a notebook to save this capture"}</strong>
        <p>OCR only saves the text on this device and excludes it from AI context.${canAI?" AI options use "+esc(cfg.provider)+" with your goal and prior summaries.":""}</p>
        ${book && canAI && !pin ? '<label class="study-remember"><input type="checkbox" id="study-remember"> For AI notes, use this notebook for future shortcuts until exit</label>' : ""}
        <div class="pending-actions">
        <button class="btn btn-primary btn-sm" id="study-local" ${disabled}>Save OCR text</button>
        ${canAI && (ask||session.Input==="ocr")?`<button class="btn btn-sm" id="study-ocr" ${disabled}>OCR + AI</button>`:""}
        ${canAI && (ask||session.Input==="image")?`<button class="btn btn-sm" id="study-generate" ${disabled}>Image + AI</button>`:""}
        <button class="btn btn-sm" id="study-discard" ${session.Busy?"disabled":""}>Discard</button></div></div></div>`:""}
      <section class="study-feed">
        <div class="study-title"><input id="book-name" aria-label="Notebook name" maxlength="100" value="${esc(book.Title)}">
        <button type="button" class="btn btn-sm" id="study-listen" ${book.Count?"":"disabled"}>Listen</button>
        <details class="book-actions"><summary aria-label="Notebook actions">•••</summary><div>
        <button class="btn btn-sm" id="study-pin">${pin?"Unpin shortcut":"Use for shortcut"}</button>
        <button class="btn btn-sm" id="study-edit">Notebook settings</button>
        <button class="btn btn-sm" id="study-source">Section settings</button>
        <button class="btn btn-sm" id="study-section-read">Listen to section</button>
        <button class="btn btn-sm" id="study-section-pdf">Export section PDF</button>
        <button class="btn btn-sm" id="study-md">Export Markdown</button><button class="btn btn-sm" id="study-pdf">Save as PDF</button></div></details></div>
        <p class="study-goal">${esc(book.Goal)}</p>
        <details class="find-notes"><summary>Find in notebook</summary><form class="study-search"><input type="search" aria-label="Find text" placeholder="Find text"><button class="btn btn-sm">Find next</button></form></details>
        <div class="editing-bar"><div role="toolbar" aria-label="Text formatting"></div></div>
        <article class="study-paper" id="study-document"><div class="writing-area"></div></article>
      </section>`;
      view.querySelector("#study-back").onclick=()=>reset(null);
      const documentEditor=openDocument({view,state,book,notes:data.notes});
      const click=(id,fn)=>view.querySelector("#study-"+id)?.addEventListener("click",async e=>{
        const button=e.currentTarget;
        if(!await documentEditor.flush())return;
        button.disabled=true;
        const menu=button.closest(".book-actions"); if(menu)menu.open=false;
        try { await fn(button); } catch(err) { showToast(err.message,"error"); await load(); }
        finally { button.disabled=false; }
      });

      const edit=(existing,note)=>editor(existing,note,async value=>{
        if(!await documentEditor.flush())throw Error("Save the document before editing settings.");
        if(note) await request("edit",{book,note:value});
        else {const saved=await request("book",{book:value});return reset(saved.ID);}
        await load();
      },async ()=>{
        await request(note?"delete-note":"delete-book",{book,note});
        await reset(note?book.ID:null);
      });
      click("edit",()=>edit(book));
      function currentSection(){
        const section=documentEditor.current();
        if(!section)showToast("Click in a section first.");
        return section;
      }
      click("source",()=>{const note=currentSection(); if(note)edit(book,note)});
      click("section-pdf",async()=>{const note=currentSection();if(note)await exportBook(book,true,note)});
      bindSpeech(view.querySelector("#study-listen"),async()=>{
        if(!await documentEditor.flush())throw Error("Save changes before listening.");
        return {Book:book.ID};
      },"Listen");
      bindSpeech(view.querySelector("#study-section-read"),async()=>{
        if(!await documentEditor.flush())throw Error("Save changes before listening.");
        const note=currentSection();
        if(!note)throw Error("No section selected");
        return {Text:note.Markdown};
      },"Listen to section");
      click("capture",async ()=>{
        const result=await request("capture",{});
        if(result.saved){showToast("Study note added","success");await reset(result.saved);}
        else await load();
      });
      click("discard",async()=>{await request("discard",{capture});await load();});
      async function generate(button,input) {
        if(input!=="local"&&!cfg?.enabled)return actions.showExplainSettings(true);
        view.querySelectorAll(".pending-actions button").forEach(el=>el.disabled=true);
        button.textContent=input==="local"?"Saving text…":input==="ocr"?"Reading text…":"Checking topic…";
        view.querySelector("#study-discard").disabled=true;
        if (input!=="local" && view.querySelector("#study-remember")?.checked) await request("pin",{book});
        await request("generate",{book,capture,input});showToast("Added to "+book.Title,"success");await reset(book.ID);
      }
      click("local",button=>generate(button,"local"));
      click("generate",button=>generate(button,"image"));
      click("ocr",button=>generate(button,"ocr"));
      click("pin",async()=>{
        if(cfg?.enabled&&!pin&&!confirm("Automatically send each "+shortcut+" selection, learning goal and relevant summaries to "+cfg.provider+" for "+book.Title+" until you stop auto-add or exit?")) return;
        await request("pin",{book:pin?{}:book});await load();
      });
      click("md",()=>exportBook(book,false));
      click("pdf",()=>exportBook(book,true));
      const search=view.querySelector(".study-search");
      if(search)search.onsubmit=e=>{e.preventDefault();const q=search.querySelector("input").value.trim();if(q)documentEditor.find(q)};
    } catch(err) { if(view.isConnected&&current===version)view.textContent=err.message; }
  };
  load();
}
