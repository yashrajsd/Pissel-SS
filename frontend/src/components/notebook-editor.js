import { showToast } from "./ui.js";
import { api } from "../services/api.js";

let toolkit;
export async function loadEditor() {
  toolkit ||= await import("./editor.js");
}
export function richHTML(text) {
  return toolkit.formattedHTML(text);
}

export function openDocument({ view, state, book, notes }) {
  const target = view.querySelector(".writing-area");
  const status = view.querySelector("#save-state");
  const title = view.querySelector("#book-name");
  const listen = view.querySelector("#study-listen");
  let saved = [],
    timer,
    writing,
    revision = 0,
    committed = 0,
    closed = false;
  const privateKeys = new Set(
    notes.filter((n) => n.LocalOnly).map((n) => n.ID),
  );
  const parts = notes.map((n) => toolkit.makePart(n, n.ID));
  if (!parts.length)
    parts.push({ type: "part", content: [{ type: "paragraph" }] });
  const editor = toolkit.startEditor(
    target,
    view.querySelector("[role=toolbar]"),
    parts,
    changed,
    flush,
  );
  editor.state.doc.forEach((node, _, i) => {
    if (notes[i]) saved.push({ node, note: notes[i] });
  });
  function indicate(text, error = false) {
    status.textContent = text;
    status.disabled = !error;
    status.classList.toggle("failed", error);
  }
  function changed() {
    revision++;
    indicate("Saving…");
    clearTimeout(timer);
    timer = setTimeout(flush, 550);
  }
  title.oninput = changed;
  title.onblur = () => {
    if (!title.value.trim()) {
      title.value = book.Title;
      changed();
    }
  };
  title.onkeydown = (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      editor.commands.focus("start");
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      flush();
    }
  };
  const warn = (e) => {
    if (revision !== committed) {
      e.preventDefault();
      e.returnValue = true;
    }
  };
  const blur = () => {
    if (revision !== committed) flush();
  };
  window.addEventListener("beforeunload", warn);
  window.addEventListener("blur", blur);
  document.addEventListener("visibilitychange", blur);
  status.onclick = flush;
  target.onmousedown = (e) => {
    const root = editor.view.dom;
    if (
      e.target === target ||
      (e.target === root &&
        e.clientY > root.lastElementChild.getBoundingClientRect().bottom)
    ) {
      e.preventDefault();
      const chain = editor.chain().focus("end");
      if (editor.state.doc.lastChild.lastChild.content.size)
        chain.insertContentAt(editor.state.doc.content.size - 1, {
          type: "paragraph",
        });
      chain.run();
    }
  };
  function snapshot() {
    const byKey = new Map(saved.map((item) => [item.node.attrs.key, item]));
    const rows = [];
    editor.state.doc.forEach((node) => {
      const old = byKey.get(node.attrs.key);
      byKey.delete(node.attrs.key);
      if (old?.node === node) {
        rows.push(old);
        return;
      }
      const Markdown = toolkit.serializePart(node);
      if (!Markdown.trim()) return;
      const heading = node.firstChild?.type.name === "heading";
      const Title =
        Array.from(
          node.textBetween(0, node.content.size, "\n").trim().split("\n")[0],
        )
          .slice(0, 120)
          .join("") || "Untitled";
      const note = {
        ID: old?.note.ID || "",
        Title,
        Markdown,
        Inline: true,
        Formatted: true,
        Continuation: !heading && rows.length > 0,
        LocalOnly: Boolean(
          old?.note.LocalOnly || privateKeys.has(node.attrs.key),
        ),
        Created: old?.note.Created || new Date().toISOString(),
      };
      rows.push({ node, note });
    });
    // A selection spanning boundaries may merge private OCR into adjacent text.
    const unchanged = new Set(saved.map((s) => s.node));
    const retained = new Set(rows.map((r) => r.note.ID));
    const lostPrivate = saved.some(
      (s) => s.note.LocalOnly && !retained.has(s.note.ID),
    );
    const Parts = rows.map(({ node, note }) => {
      if (unchanged.has(node)) return { ID: note.ID };
      if (lostPrivate) note.LocalOnly = true;
      if (note.LocalOnly) privateKeys.add(node.attrs.key);
      return note;
    });
    return {
      rows,
      body: {
        book: { ...book },
        title: title.value.trim(),
        base: saved.map((s) => s.note.ID),
        parts: Parts,
      },
    };
  }
  async function drain() {
    while (committed !== revision) {
      const version = revision;
      const { rows, body } = snapshot();
      if (!body.title) throw Error("Enter a notebook name to save.");
      const result = await api.notebooks("document", body);
      rows.forEach(({ note }, i) => (note.ID = result.IDs[i]));
      saved = rows;
      Object.assign(book, result.Book);
      listen.disabled = !book.Count;
      committed = version;
    }
    indicate("Saved");
  }
  function flush() {
    clearTimeout(timer);
    if (writing) return writing;
    if (closed || revision === committed) return Promise.resolve(true);
    indicate("Saving…");
    writing = drain()
      .then(() => true)
      .catch((err) => {
        indicate("Not saved · Retry", true);
        showToast(err.message, "error");
        return false;
      })
      .finally(() => {
        writing = null;
      });
    return writing;
  }
  function destroy() {
    closed = true;
    clearTimeout(timer);
    window.removeEventListener("beforeunload", warn);
    window.removeEventListener("blur", blur);
    document.removeEventListener("visibilitychange", blur);
    editor.destroy();
    if (state.noteEditor === controller) state.noteEditor = null;
  }
  const controller = {
    flush,
    book,
    async leave() {
      if (!(await flush()) || closed) return false;
      destroy();
      return true;
    },
    current() {
      const anchor = editor.state.selection.$from;
      return saved.find(
        (row) => row.node === editor.state.doc.child(anchor.index(0)),
      )?.note;
    },
    async append() {
      if (!(await flush()) || closed) return;
      const before = saved,
        offset = saved.length;
      const batch = await api.notebooks(
        "page?" + new URLSearchParams({ id: book.ID, offset: saved.length }),
      );
      if (closed || !batch.notes.length) return;
      if (before !== saved || offset !== saved.length || revision !== committed)
        return controller.append();
      for (const n of batch.notes) if (n.LocalOnly) privateKeys.add(n.ID);
      const { doc, tr, schema } = editor.state;
      const added = batch.notes.map((n) =>
        schema.nodeFromJSON(toolkit.makePart(n, n.ID)),
      );
      if (!saved.length && editor.isEmpty)
        tr.replaceWith(0, doc.content.size, added);
      else tr.insert(doc.content.size, added);
      editor.view.dispatch(
        tr.setMeta("preventUpdate", true).setMeta("addToHistory", false),
      );
      added.forEach((node, i) => saved.push({ node, note: batch.notes[i] }));
      Object.assign(book, batch.book);
      listen.disabled = false;
    },
    find(query) {
      let first, next;
      editor.state.doc.descendants((n, pos) => {
        if (!n.isText) return;
        const i = n.text.toLocaleLowerCase().indexOf(query.toLocaleLowerCase());
        if (i < 0) return;
        const match = { from: pos + i, to: pos + i + query.length };
        first ??= match;
        if (match.from >= editor.state.selection.to) next ??= match;
      });
      if (next || first)
        editor
          .chain()
          .focus()
          .setTextSelection(next || first)
          .scrollIntoView()
          .run();
      else showToast("No matches");
    },
  };
  state.noteEditor = controller;
  return controller;
}
