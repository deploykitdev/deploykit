// Sets the theme before first paint, from the saved choice or, while the
// choice is System, the system's; then follows the system's changes. It is
// a file, not an inline script, because the Content Security Policy
// allows only the app's own files. src/theme.ts writes the same key.
(function () {
  var media = matchMedia("(prefers-color-scheme: dark)");
  function apply() {
    var choice = localStorage.getItem("deploykit-theme");
    var dark = choice === "dark" || (choice !== "light" && media.matches);
    document.documentElement.classList.toggle("dark", dark);
  }
  apply();
  media.addEventListener("change", apply);
  addEventListener("storage", apply);
})();
