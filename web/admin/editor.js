// Markdown editor for the admin: a toolbar, keyboard shortcuts and a word count around a plain
// <textarea data-markdown-editor>. No dependencies; without JavaScript the textarea still works.
(() => {
  "use strict";

  const area = document.querySelector("textarea[data-markdown-editor]");
  if (!area) return;

  // replaceSelection swaps the selected text, then selects [from, to) inside the new text.
  function replaceSelection(text, from, to) {
    const start = area.selectionStart;
    area.focus();
    // execCommand keeps Ctrl+Z working; setRangeText is the fallback where it is unsupported.
    if (!document.execCommand("insertText", false, text)) {
      area.setRangeText(text, area.selectionStart, area.selectionEnd, "end");
      area.dispatchEvent(new Event("input", { bubbles: true }));
    }
    area.setSelectionRange(start + from, start + to);
  }

  // selected returns the selected text, or the placeholder when nothing is selected.
  function selected(placeholder) {
    return area.value.slice(area.selectionStart, area.selectionEnd) || placeholder;
  }

  // wrap puts marks around the selection (**bold**) and keeps the inner text selected.
  function wrap(before, after, placeholder) {
    const inner = selected(placeholder);
    replaceSelection(before + inner + after, before.length, before.length + inner.length);
  }

  // prefixLines adds a prefix to every line the selection touches ("- ", "> ", "## ").
  function prefixLines(prefix) {
    const v = area.value;
    let selEnd = area.selectionEnd;
    // A selection of whole lines ends right after a newline: don't touch the next line.
    if (selEnd > area.selectionStart && v[selEnd - 1] === "\n") selEnd--;
    const start = v.lastIndexOf("\n", area.selectionStart - 1) + 1;
    let end = v.indexOf("\n", selEnd);
    if (end === -1) end = v.length;
    area.setSelectionRange(start, end);
    const text = v.slice(start, end).split("\n").map((line) => prefix + line).join("\n");
    replaceSelection(text, 0, text.length);
  }

  // link turns the selection into [text](https://) and selects the URL to type over.
  function link() {
    const text = selected("link text");
    const url = "https://";
    replaceSelection(`[${text}](${url})`, text.length + 3, text.length + 3 + url.length);
  }

  // key: the Ctrl/Cmd shortcut, if any.
  const actions = [
    { label: "B", name: "Bold", key: "b", run: () => wrap("**", "**", "bold text") },
    { label: "I", name: "Italic", key: "i", run: () => wrap("*", "*", "italic text") },
    { label: "H2", name: "Heading", run: () => prefixLines("## ") },
    { label: "Link", name: "Link", key: "k", run: link },
    { label: "List", name: "Bulleted list", run: () => prefixLines("- ") },
    { label: "Quote", name: "Quote", run: () => prefixLines("> ") },
    { label: "Code", name: "Inline code", run: () => wrap("`", "`", "code") },
  ];

  // Toolbar above the textarea.
  const toolbar = document.createElement("div");
  toolbar.className = "admin-toolbar";
  toolbar.setAttribute("role", "toolbar");
  toolbar.setAttribute("aria-label", "Markdown formatting");
  toolbar.setAttribute("aria-controls", area.id);
  for (const action of actions) {
    const button = document.createElement("button");
    button.type = "button"; // not a submit button
    button.textContent = action.label;
    button.title = action.key ? `${action.name} (Ctrl+${action.key.toUpperCase()})` : action.name;
    button.setAttribute("aria-label", action.name);
    button.addEventListener("click", action.run);
    toolbar.append(button);
  }
  area.before(toolbar);

  // Shortcuts: Ctrl (Cmd on a Mac) + key, no other modifiers.
  area.addEventListener("keydown", (e) => {
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
    const action = actions.find((a) => a.key === e.key.toLowerCase());
    if (action) {
      e.preventDefault();
      action.run();
    }
  });

  // Word count and reading time (about 200 words a minute) under the textarea.
  const count = document.createElement("p");
  count.className = "admin-wordcount";
  count.setAttribute("aria-live", "polite");
  const updateCount = () => {
    const words = (area.value.match(/\S+/g) || []).length;
    count.textContent = `${words} words · ~${Math.max(1, Math.round(words / 200))} min read`;
  };
  area.addEventListener("input", updateCount);
  area.after(count);
  updateCount();

  // Warn before leaving the page with unsent changes; submitting the form is fine.
  const form = area.form;
  let dirty = false;
  form.addEventListener("input", () => { dirty = true; });
  form.addEventListener("submit", (e) => {
    // The live preview submits too (into its iframe): that sends nothing for good.
    if (!e.submitter || !("previewButton" in e.submitter.dataset)) dirty = false;
  });
  window.addEventListener("beforeunload", (e) => {
    if (dirty) e.preventDefault();
  });
})();
