export type ThemePref = "system" | "light" | "dark"
export type ColorScheme = "light" | "dark"

// Dark is the factory default: no saved choice means dark; "system" is an explicit choice.
const storageKey = "t12-theme"
const query = "(prefers-color-scheme: dark)"

export function readThemePref(): ThemePref {
  try {
    const v = localStorage.getItem(storageKey)
    return v === "light" || v === "system" ? v : "dark"
  } catch {
    return "dark"
  }
}

export function saveThemePref(pref: ThemePref) {
  try {
    localStorage.setItem(storageKey, pref)
  } catch {
    return
  }
}

export function systemScheme(): ColorScheme {
  return window.matchMedia(query).matches ? "dark" : "light"
}

export function resolveScheme(pref: ThemePref): ColorScheme {
  return pref === "system" ? systemScheme() : pref
}

// The meta tag tells the browser which scheme to paint its own canvas and controls in; theme-init.js set it first.
export function applyScheme(scheme: ColorScheme) {
  document.documentElement.classList.toggle("dark", scheme === "dark")
  document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')?.setAttribute("content", scheme)
}

export function watchSystemScheme(onChange: () => void): () => void {
  const list = window.matchMedia(query)
  list.addEventListener("change", onChange)
  return () => list.removeEventListener("change", onChange)
}
