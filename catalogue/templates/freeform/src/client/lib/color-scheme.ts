import { useSyncExternalStore } from "react"

const query = "(prefers-color-scheme: dark)"

export type ColorScheme = "light" | "dark"

function media(): MediaQueryList | undefined {
  return typeof window === "undefined" || !window.matchMedia ? undefined : window.matchMedia(query)
}

export function currentColorScheme(): ColorScheme {
  return media()?.matches ? "dark" : "light"
}

export function subscribeColorScheme(onChange: () => void): () => void {
  const list = media()
  list?.addEventListener("change", onChange)
  return () => list?.removeEventListener("change", onChange)
}

export function applyColorScheme(root: HTMLElement): () => void {
  const apply = () => root.classList.toggle("dark", currentColorScheme() === "dark")
  apply()
  return subscribeColorScheme(apply)
}

export function useColorScheme(): ColorScheme {
  return useSyncExternalStore(subscribeColorScheme, currentColorScheme, () => "light")
}
