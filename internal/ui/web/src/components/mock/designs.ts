import { useCallback, useState } from "react"

/**
 * The designs a mock can be drawn in. The factory decides what each screen contains and how it is composed; the
 * design is only the skin the person puts on it. The ids are the ones the server draws (`mockui_design.go`);
 * "auto" lets the server pick the design that suits the project.
 */
export type MockDesign = "auto" | "circuit" | "paddock" | "brand"
export type ChosenDesign = Exclude<MockDesign, "auto">

export const mockDesigns: { id: ChosenDesign; label: string; hint: string }[] = [
  { id: "circuit", label: "Dark", hint: "turbo-12f, dark" },
  { id: "paddock", label: "Light", hint: "turbo-12f, light" },
  { id: "brand", label: "Project colours", hint: "The colours and type drawn for this project" },
]

const pagesInTheirOwnColours = new Set(["countdown", "landing", "game", "portfolio", "blog", "ecommerce"])

/** The design the server draws when none is asked for: apps in the dark turbo-12f design, pages in their own colours. */
export function suggestedDesign(template: string): ChosenDesign {
  return pagesInTheirOwnColours.has(template) ? "brand" : "circuit"
}

/** What the tiny preview of a design is drawn with. */
export function designSwatch(id: ChosenDesign, palette: string[] | undefined): { bg: string; fg: string; accent: string } {
  if (id === "circuit") return { bg: "#0c0c0c", fg: "#ffffff", accent: "#ff96ff" }
  if (id === "paddock") return { bg: "#faf8fa", fg: "#141016", accent: "#9e219e" }
  const [bg = "#ffffff", primary = "#6366f1"] = palette ?? []
  const n = parseInt(bg.replace("#", "").padEnd(6, "0").slice(0, 6), 16)
  const lum = ((n >> 16) & 255) * 0.299 + ((n >> 8) & 255) * 0.587 + (n & 255) * 0.114
  return { bg, fg: lum < 140 ? "#ffffff" : "#111111", accent: primary }
}

const known = new Set<string>(["circuit", "paddock", "brand"])

/** The pit wall design was retired; whoever chose it gets the dark design, which is its closest. */
const retired: Record<string, ChosenDesign> = { pitwall: "circuit" }

const storageKey = (conversation: string) => `t12.mock-design.${conversation}`

/** The design the person chose for this conversation, or "auto". Storage that cannot be read is no choice. */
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
    // The choice then lasts until the viewer closes.
  }
}

/** The design of one conversation's mock; the choice is kept per conversation. */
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
