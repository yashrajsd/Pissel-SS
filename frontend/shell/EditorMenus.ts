import type { Editor, ChainedCommands } from "@tiptap/core";

type Command = [
  string,
  string,
  string,
  (chain: ChainedCommands) => ChainedCommands,
];
const commands: Command[] = [
  ["Text", "¶", "paragraph normal", (c) => c.setParagraph()],
  ["Heading 1", "H1", "h1 title", (c) => c.setHeading({ level: 1 })],
  ["Heading 2", "H2", "h2 subtitle", (c) => c.setHeading({ level: 2 })],
  ["Heading 3", "H3", "h3", (c) => c.setHeading({ level: 3 })],
  ["Checklist", "☑", "task todo to-do check box", (c) => c.toggleTaskList()],
  ["Bulleted list", "• ≡", "unordered", (c) => c.toggleBulletList()],
  ["Numbered list", "1 ≡", "ordered", (c) => c.toggleOrderedList()],
  [
    "Table",
    "⊞",
    "grid",
    (c) => c.insertTable({ rows: 3, cols: 3, withHeaderRow: true }),
  ],
  ["Code block", "</>", "snippet pre", (c) => c.setCodeBlock()],
  ["Quote", "❝", "blockquote", (c) => c.setBlockquote()],
  ["Divider", "―", "horizontal rule line", (c) => c.setHorizontalRule()],
];

// Nested tables and multi-block cells cannot round-trip through Markdown.
const tableCommands: Command[] = [
  ["Add row below", "↓", "insert row", (c) => c.addRowAfter()],
  ["Add column right", "→", "insert column", (c) => c.addColumnAfter()],
  ["Add row above", "↑", "insert row", (c) => c.addRowBefore()],
  ["Add column left", "←", "insert column", (c) => c.addColumnBefore()],
];
export function attachMenus(editor: Editor, fill: (bar: HTMLElement) => void) {
  const root = editor.view.dom;
  function popup(kind: string, role: string, label: string) {
    const el = document.createElement("div");
    el.className = "note-pop " + kind;
    el.setAttribute("role", role);
    el.setAttribute("aria-label", label);
    el.hidden = true;
    el.onmousedown = (e) => e.preventDefault();
    document.body.append(el);
    return el;
  }
  const list = popup("slash-list", "listbox", "Insert block");
  list.id = "note-commands";
  const bubble = popup("selection-tools", "toolbar", "Format selection");
  fill(bubble);
  let dismissedAt = -1;
  let results: Command[] = [],
    active = 0,
    start = -1,
    frame = 0;
  const close = () => {
    list.hidden = bubble.hidden = true;
    root.removeAttribute("aria-activedescendant");
    root.removeAttribute("aria-controls");
    start = -1;
  };
  function position() {
    const isList = !list.hidden;
    const el = isList ? list : bubble;
    if (el.hidden) return;
    const { from, to, head } = editor.state.selection;
    const a = editor.view.coordsAtPos(isList ? to : from);
    const b = isList ? a : editor.view.coordsAtPos(to);
    const edge = head === from ? a : b;
    const top = Math.max(
      8,
      root
        .closest(".study")
        ?.querySelector(".editing-bar")
        ?.getBoundingClientRect().bottom ?? 0,
    );
    const floor = innerHeight - 8;
    if (edge.bottom < top || edge.top > floor) {
      el.style.visibility = "hidden";
      return;
    }
    el.style.visibility = "visible";
    const x = isList
      ? a.left - 8
      : (Math.abs(a.top - b.top) < 5 ? (a.left + b.left) / 2 : edge.left) -
        el.offsetWidth / 2;
    const above = a.top - 8 - el.offsetHeight;
    const below = b.bottom + 8;
    const y =
      !isList && above >= top
        ? above
        : below + el.offsetHeight <= floor
          ? below
          : above >= top
            ? above
            : edge.top > innerHeight / 2
              ? edge.top - el.offsetHeight - 8
              : edge.bottom + 8;
    el.style.left =
      Math.max(8, Math.min(innerWidth - el.offsetWidth - 8, x)) + "px";
    el.style.top = Math.max(8, Math.min(floor - el.offsetHeight, y)) + "px";
  }
  function schedule() {
    if (!frame)
      frame = requestAnimationFrame(() => {
        frame = 0;
        position();
      });
  }
  function highlight(index: number) {
    active = index;
    Array.from(list.children).forEach((item, i) =>
      item.setAttribute("aria-selected", String(i === index)),
    );
    const option = list.children[index] as HTMLElement;
    root.setAttribute("aria-activedescendant", option.id);
    if (option.offsetTop < list.scrollTop) list.scrollTop = option.offsetTop;
    else if (
      option.offsetTop + option.offsetHeight >
      list.scrollTop + list.clientHeight
    )
      list.scrollTop =
        option.offsetTop + option.offsetHeight - list.clientHeight;
  }
  function choose(i: number) {
    const range = { from: start, to: editor.state.selection.to };
    close();
    // Table commands compute cell offsets from the post-deletion document.
    const table = editor.isActive("table");
    if (table) editor.commands.deleteRange(range);
    const chain = editor.chain().focus();
    results[i][3](table ? chain : chain.deleteRange(range))
      .scrollIntoView()
      .run();
  }
  function refresh() {
    const { selection: s } = editor.state;
    if (!editor.isFocused || editor.view.composing) return close();
    if (!s.empty) {
      close();
      if (
        !s.$from.parent.type.spec.code &&
        editor.state.doc.textBetween(s.from, s.to).trim()
      ) {
        bubble.hidden = false;
        schedule();
      }
      return;
    }
    const { $from } = s;
    if (
      !$from.parent.isTextblock ||
      $from.parent.type.spec.code ||
      editor.isActive("code")
    )
      return close();
    const before = $from.parent.textBetween(
      Math.max(0, $from.parentOffset - 40),
      $from.parentOffset,
      "",
      " ",
    );
    const match = before.match(/(?:^|\s)\/([\w -]{0,32})$/);
    if (!match) {
      dismissedAt = -1;
      return close();
    }
    if (s.from - match[1].length - 1 === dismissedAt) return close();
    dismissedAt = -1;
    start = s.from - match[1].length - 1;
    const query = match[1].toLowerCase();
    const available = editor.isActive("table") ? tableCommands : commands;
    results = available.filter(([name, , keywords]) =>
      (name + " " + keywords).toLowerCase().includes(query),
    );
    results.sort(
      ([a], [b]) =>
        Number(b.toLowerCase().startsWith(query)) -
        Number(a.toLowerCase().startsWith(query)),
    );
    if (!results.length) return close();
    bubble.hidden = true;
    list.replaceChildren();
    results.forEach(([name, icon], i) => {
      const row = document.createElement("button");
      row.id = "block-option-" + i;
      row.type = "button";
      row.tabIndex = -1;
      row.setAttribute("role", "option");
      row.setAttribute("aria-label", name);
      const glyph = document.createElement("span");
      glyph.textContent = icon;
      row.append(glyph, name);
      row.onmousemove = () => highlight(i);
      row.onclick = () => choose(i);
      list.append(row);
    });
    root.setAttribute("aria-controls", list.id);
    list.hidden = false;
    list.scrollTop = 0;
    highlight(0);
    schedule();
  }
  function outside(e: Event) {
    const node = e.target as globalThis.Node;
    if (!list.contains(node) && !bubble.contains(node)) close();
  }
  editor.on("transaction", refresh);
  editor.on("blur", close);
  document.addEventListener("pointerdown", outside, true);
  window.addEventListener("scroll", schedule, true);
  window.addEventListener("resize", schedule);
  editor.on("destroy", () => {
    cancelAnimationFrame(frame);
    document.removeEventListener("pointerdown", outside, true);
    window.removeEventListener("scroll", schedule, true);
    window.removeEventListener("resize", schedule);
    list.remove();
    bubble.remove();
  });
  return (event: KeyboardEvent) => {
    if (event.isComposing || event.ctrlKey || event.metaKey || event.altKey)
      return false;
    if (event.key === "Escape" && (!list.hidden || !bubble.hidden)) {
      dismissedAt = start;
      close();
      return true;
    }
    if (list.hidden) return false;
    if (event.key === "Enter" || event.key === "Tab") {
      choose(active);
      return true;
    }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      highlight(
        (active + results.length + (event.key === "ArrowDown" ? 1 : -1)) %
          results.length,
      );
      return true;
    }
    return false;
  };
}
