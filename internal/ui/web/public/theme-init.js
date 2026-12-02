// Applies the saved theme before the first paint, so a light-theme reader never sees a dark flash.
// Mirrors readThemePref/resolveScheme in src/lib/theme.ts: no saved choice means dark.
try {
  var pref = localStorage.getItem("t12-theme")
  if (pref === "light" || (pref === "system" && !matchMedia("(prefers-color-scheme: dark)").matches)) {
    document.documentElement.classList.remove("dark")
    document.querySelector('meta[name="color-scheme"]').content = "light"
  }
} catch (e) {}
