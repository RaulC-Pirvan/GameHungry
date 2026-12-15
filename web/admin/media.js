// Image uploads in the review form: sends the chosen file to POST /admin/media with fetch (so
// the half-written review is not lost), then lists the review's images with buttons to use
// one as the hero or insert it into the Markdown.
(() => {
  "use strict";

  const box = document.querySelector("[data-media]");
  if (!box) return;
  const form = box.closest("form");
  const input = box.querySelector("[data-media-input]");
  const status = box.querySelector("[data-media-status]");
  const list = box.querySelector("[data-media-list]");
  const hero = form.elements.hero;
  const body = form.elements.body;
  box.hidden = false;

  // The images live under the review's slug: fixed on edit, typed in on a new review.
  const slug = () => box.dataset.slug || (form.elements.slug ? form.elements.slug.value.trim() : "");

  // message reads the server's {"error": "..."} or falls back to the HTTP status.
  async function message(res) {
    try {
      return (await res.json()).error || res.statusText;
    } catch (e) {
      return res.status === 413 ? "The file is too large." : `${res.status} ${res.statusText}`;
    }
  }

  // insertImage puts ![alt](path) at the cursor in the Markdown, keeping undo history.
  function insertImage(path) {
    const name = path.split("/").pop().replace(/-[0-9a-f]{10}\.\w+$/, "");
    const text = `![${name}](${path})`;
    body.focus();
    if (!document.execCommand("insertText", false, text)) {
      body.setRangeText(text, body.selectionStart, body.selectionEnd, "end");
      body.dispatchEvent(new Event("input", { bubbles: true }));
    }
  }

  // render shows the images; the buttons fire "input" so the live preview refreshes.
  function render(items) {
    list.replaceChildren();
    for (const item of items) {
      const li = document.createElement("li");
      const img = document.createElement("img");
      img.src = item.path;
      img.alt = "";
      img.loading = "lazy";
      const code = document.createElement("code");
      code.textContent = item.path;

      const useHero = document.createElement("button");
      useHero.type = "button";
      useHero.textContent = "Use as hero";
      useHero.addEventListener("click", () => {
        hero.value = item.path;
        hero.dispatchEvent(new Event("input", { bubbles: true }));
      });

      const insert = document.createElement("button");
      insert.type = "button";
      insert.textContent = "Insert in text";
      insert.addEventListener("click", () => insertImage(item.path));

      li.append(img, code, useHero, insert);
      list.append(li);
    }
  }

  // refresh loads the list of the current slug's images.
  async function refresh() {
    if (!slug()) return; // a new review without a slug has no images yet
    const res = await fetch(`/admin/media?slug=${encodeURIComponent(slug())}`, {
      headers: { Accept: "application/json" },
    });
    if (res.ok) {
      render(await res.json());
    } else {
      status.textContent = await message(res);
    }
  }

  input.addEventListener("change", async () => {
    const file = input.files[0];
    if (!file) return;
    const data = new FormData();
    data.append("csrf", form.elements.csrf.value);
    data.append("slug", slug());
    data.append("image", file);
    status.textContent = `Uploading ${file.name}…`;
    try {
      const res = await fetch("/admin/media", { method: "POST", body: data, headers: { Accept: "application/json" } });
      if (!res.ok) {
        status.textContent = `Upload refused: ${await message(res)}`;
        return;
      }
      const item = await res.json();
      const kb = (n) => `${Math.round(n / 1024)} KB`;
      status.textContent = `Uploaded: ${item.variants.length} WebP sizes (${item.variants.join(", ")} px); ` +
        `largest ${kb(item.size)}, original ${kb(item.original)}.`;
      await refresh();
    } catch (e) {
      status.textContent = `Upload failed: ${e.message}`;
    } finally {
      input.value = ""; // choosing the same file again uploads it again
    }
  });

  // On a new review, list the images once a slug has been typed.
  if (form.elements.slug) form.elements.slug.addEventListener("change", refresh);
  refresh();
})();
