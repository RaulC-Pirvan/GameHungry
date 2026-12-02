// Theme toggle: switches <html data-theme>, remembers the choice in localStorage.
(function () {
  const root = document.documentElement;
  const button = document.querySelector(".theme-toggle");
  if (!button) return; // page without a toggle: nothing to do

  // Label shows the theme you would switch TO.
  function render() {
    const dark = root.dataset.theme === "dark";
    button.textContent = dark ? "light" : "dark";
    button.setAttribute("aria-pressed", String(dark));
  }

  button.addEventListener("click", function () {
    const next = root.dataset.theme === "dark" ? "light" : "dark";
    if (next === "dark") {
      root.dataset.theme = "dark";
    } else {
      delete root.dataset.theme; // light is the default: no attribute
    }
    try {
      localStorage.setItem("theme", next); // may fail in private mode; the toggle still works
    } catch (e) {}
    render();
  });

  render();
})();