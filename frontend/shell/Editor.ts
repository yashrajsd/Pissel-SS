import { Editor, generateHTML, Node } from "@tiptap/core";
import { StarterKit } from "@tiptap/starter-kit";
import { TaskList, TaskItem } from "@tiptap/extension-list";
import { attachMenus } from "./EditorMenus";
import { TableKit } from "@tiptap/extension-table";
import { MarkdownManager } from "@tiptap/markdown";

// Keep document rendering local: no link, image or HTML embeds.
const blocks = [TableKit, TaskList, TaskItem.configure({ nested: true })];
const extensions = [
  StarterKit.configure({ link: false, underline: false }),
  ...blocks,
];
const markdown = new MarkdownManager({ extensions });
function parse(text: string) {
  const lines = text.split("\n");
  let fenced = false;
  const safe = lines
    .map((line) => {
      if (/^\s*```/.test(line)) fenced = !fenced;
      return fenced ? line : line.replaceAll("<", "&lt;");
    })
    .join("\n");
  return markdown.parse(safe);
}
export function formattedHTML(text: string) {
  return generateHTML(parse(text), extensions);
}

// One editable ProseMirror document. Invisible part wrappers retain capture
// identity without creating nested contenteditable elements or separate editors.
const Document = Node.create({ name: "doc", topNode: true, content: "part+" });
const Part = Node.create({
  name: "part",
  content: "block+",
  addAttributes() {
    return { key: { default: null, rendered: false } };
  },
  renderHTML() {
    return ["div", { class: "document-part" }, 0];
  },
});
export function makePart(note, key) {
  const plain = note.LocalOnly && !note.Formatted;
  const content = plain
    ? note.Markdown.split(/\r?\n/).map((line) => ({
        type: "paragraph",
        content: line ? [{ type: "text", text: line }] : [],
      }))
    : parse(note.Markdown).content || [];
  const first = content[0];
  const heading =
    first?.type === "heading" &&
    first.content?.map((t) => t.text).join("") === note.Title;
  if (
    !note.Inline &&
    !note.Continuation &&
    !heading &&
    !(note.LocalOnly && note.Markdown.startsWith(note.Title))
  ) {
    content.unshift({
      type: "heading",
      attrs: { level: 2 },
      content: [{ type: "text", text: note.Title }],
    });
  }
  return {
    type: "part",
    attrs: { key },
    content: content.length ? content : [{ type: "paragraph" }],
  };
}
export function serializePart(node) {
  return markdown.serialize({ type: "doc", content: node.toJSON().content });
}
export function startEditor(target, toolbar, parts, changed, save) {
  let menuKey: ((e: KeyboardEvent) => boolean) | undefined;
  const editor = new Editor({
    element: target,
    extensions: [
      StarterKit.configure({ document: false, link: false, underline: false }),
      ...blocks,
      Document,
      Part,
    ],
    content: { type: "doc", content: parts },
    editorProps: {
      attributes: {
        "aria-label": "Notebook content",
        role: "textbox",
        "aria-multiline": "true",
      },
      handleKeyDown(_, e) {
        if (menuKey?.(e)) return true;
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
          e.preventDefault();
          save();
          return true;
        }
        return false;
      },
    },
    onUpdate: changed,
  });
  const tools = [
    [
      "Heading 1",
      "H1",
      () => editor.chain().focus().toggleHeading({ level: 1 }).run(),
      () => editor.isActive("heading", { level: 1 }),
    ],
    [
      "Heading 2",
      "H2",
      () => editor.chain().focus().toggleHeading({ level: 2 }).run(),
      () => editor.isActive("heading", { level: 2 }),
    ],
    [
      "Bold",
      "B",
      () => editor.chain().focus().toggleBold().run(),
      () => editor.isActive("bold"),
    ],
    [
      "Italic",
      "I",
      () => editor.chain().focus().toggleItalic().run(),
      () => editor.isActive("italic"),
    ],
    [
      "Strikethrough",
      "S",
      () => editor.chain().focus().toggleStrike().run(),
      () => editor.isActive("strike"),
    ],
    [
      "Bulleted list",
      "• ≡",
      () => editor.chain().focus().toggleBulletList().run(),
      () => editor.isActive("bulletList"),
    ],
    [
      "Numbered list",
      "1 ≡",
      () => editor.chain().focus().toggleOrderedList().run(),
      () => editor.isActive("orderedList"),
    ],
    [
      "Quote",
      "❝",
      () => editor.chain().focus().toggleBlockquote().run(),
      () => editor.isActive("blockquote"),
    ],
    [
      "Inline code",
      "<>",
      () => editor.chain().focus().toggleCode().run(),
      () => editor.isActive("code"),
    ],
    ["Undo", "↶", () => editor.chain().focus().undo().run(), () => false],
    ["Redo", "↷", () => editor.chain().focus().redo().run(), () => false],
  ] as const;
  function addTool(
    parent: HTMLElement,
    [name, label, apply, active]: (typeof tools)[number],
  ) {
    const b = document.createElement("button");
    b.type = "button";
    b.title = name;
    b.setAttribute("aria-label", name);
    b.textContent = label;
    b.onmousedown = (e) => e.preventDefault();
    b.onclick = () => apply();
    parent.append(b);
    return () => b.setAttribute("aria-pressed", String(active()));
  }
  const buttons = tools.map((tool) => addTool(toolbar, tool));
  const update = () => buttons.forEach((refresh) => refresh());
  menuKey = attachMenus(editor, (bubble) => {
    for (const tool of tools.slice(0, -2)) buttons.push(addTool(bubble, tool));
  });
  editor.on("transaction", update);
  update();
  return editor;
}
