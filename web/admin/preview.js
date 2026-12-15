// Live preview for the review form: posts the form into an iframe next to it, rendered by the
// server with the public review template, half a second after you stop typing.
// Without JavaScript the "Preview" button still works and opens the preview in a new tab.
(() => {
  "use strict";

  const button = document.querySelector("button[data-preview-button]");
  if (!button) return;
  const form = button.form;
  const DELAY = 500; // ms of quiet before refreshing

  // Side panel: a status line and the iframe the button's formtarget points at.
  const panel = document.createElement("aside");
  panel.className = "admin-preview";
  panel.setAttribute("aria-label", "Live preview");

  const head = document.createElement("p");
  head.className = "admin-preview-head";
  const status = document.createElement("span");
  status.setAttribute("aria-live", "polite");
  head.append("Live preview ", status);

  const frame = document.createElement("iframe");
  frame.name = button.formTarget; // the form posts here instead of a new tab
  frame.title = "Live preview of the review";

  panel.append(head, frame);
  form.parentElement.append(panel);
  button.hidden = true; // the panel replaces the button

  let timer = 0;
  let scrollY = 0;

  // refresh re-renders the preview, remembering where the reader had scrolled to.
  function refresh() {
    try {
      scrollY = frame.contentWindow.scrollY; // same origin, so readable
    } catch (e) {
      scrollY = 0;
    }
    status.textContent = "· updating…";
    form.requestSubmit(button); // formnovalidate: half-written forms preview too
  }

  frame.addEventListener("load", () => {
    try {
      // Browsers differ on whether the empty iframe fires "load": ignore it either way.
      if (frame.contentWindow.location.href === "about:blank") return;
      frame.contentWindow.scrollTo(0, scrollY);
    } catch (e) {
      // not readable: nothing to restore
    }
    status.textContent = "· up to date";
  });

  form.addEventListener("input", () => {
    clearTimeout(timer);
    status.textContent = "· waiting…";
    timer = setTimeout(refresh, DELAY);
  });

  refresh();
})();
