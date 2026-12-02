import { useCallback, useState } from "react"

export type MockDesign = "auto" | "circuit" | "paddock" | "brand"
export type ChosenDesign = Exclude<MockDesign, "auto">

export const mockDesigns: { id: ChosenDesign; label: string; hint: string }[] = [
  { id: "circuit", label: "Dark", hint: "turbo-12f, dark" },
  { id: "paddock", label: "Light", hint: "turbo-12f, light" },
  { id: "brand", label: "Project colours", hint: "The colours and type drawn for this project" },
]

const pagesInTheirOwnColours = new Set(["countdown", "landing", "game", "portfolio", "blog", "ecommerce"])

export function suggestedDesign(template: string): ChosenDesign {
  return pagesInTheirOwnColours.has(template) ? "brand" : "circuit"
}

export function designSwatch(id: ChosenDesign, palette: string[] | undefined): { bg: string; fg: string; accent: string } {
  if (id === "circuit") return { bg: "#0c0c0c", fg: "#ffffff", accent: "#ff96ff" }
  if (id === "paddock") return { bg: "#faf8fa", fg: "#141016", accent: "#9e219e" }
  const [bg = "#ffffff", primary = "#6366f1"] = palette ?? []
  const n = parseInt(bg.replace("#", "").padEnd(6, "0").slice(0, 6), 16)
  const lum = ((n >> 16) & 255) * 0.299 + ((n >> 8) & 255) * 0.587 + (n & 255) * 0.114
  return { bg, fg: lum < 140 ? "#ffffff" : "#111111", accent: primary }
}

const known = new Set<string>(["circuit", "paddock", "brand"])

const retired: Record<string, ChosenDesign> = { pitwall: "circuit" }

const storageKey = (conversation: string) => `t12.mock-design.${conversation}`

export function readMockDesign(conversation: string): MockDesign {
  try {
    const v = window.localStorage.getItem(storageKey(conversation))
    if (v && known.has(v)) return v as ChosenDesign
    if (v && retired[v]) {
      window.localStorage.setItem(storageKey(conversation), retired[v])
      return retired[v]
    }
    return "auto"
  } catch {
    return "auto"
  }
}

function writeMockDesign(conversation: string, design: MockDesign) {
  try {
    if (design === "auto") window.localStorage.removeItem(storageKey(conversation))
    else window.localStorage.setItem(storageKey(conversation), design)
  } catch {
  }
}

export function useMockDesign(conversation: string) {
  const [design, setDesign] = useState(() => readMockDesign(conversation))
  const choose = useCallback(
    (next: MockDesign) => {
      writeMockDesign(conversation, next)
      setDesign(next)
    },
    [conversation],
  )
  return [design, choose] as const
}
