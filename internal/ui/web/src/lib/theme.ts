export type ThemePref = "system" | "light" | "dark"
export type ColorScheme = "light" | "dark"

const storageKey = "t12-theme"
const query = "(prefers-color-scheme: dark)"

export function readThemePref(): ThemePref {
  try {
    const v = localStorage.getItem(storageKey)
    return v === "light" || v === "dark" ? v : "system"
  } catch {
    return "system"
  }
}

export function saveThemePref(pref: ThemePref) {
  try {
    if (pref === "system") localStorage.removeItem(storageKey)
    else localStorage.setItem(storageKey, pref)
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

export function applyScheme(scheme: ColorScheme) {
  document.documentElement.classList.toggle("dark", scheme === "dark")
}

export function watchSystemScheme(onChange: () => void): () => void {
  const list = window.matchMedia(query)
  list.addEventListener("change", onChange)
  return () => list.removeEventListener("change", onChange)
}
