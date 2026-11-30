import { useCallback, useState } from "react"

/**
 * The designs a mock can be drawn in. The factory decides what each screen contains and how it is composed; the
 * design is only the skin the person puts on it. The ids are the ones the server draws (`mockui_design.go`);
 * "auto" lets the server pick the design that suits the project.
 */
export type MockDesign = "auto" | "circuit" | "paddock" | "pitwall" | "brand"

export const mockDesigns: { id: MockDesign; label: string; hint: string }[] = [
  { id: "auto", label: "Suggested", hint: "The design that suits this project" },
  { id: "circuit", label: "Circuit", hint: "turbo-12f, dark, with a sidebar" },
  { id: "paddock", label: "Paddock", hint: "turbo-12f, light, with a top bar" },
  { id: "pitwall", label: "Pit wall", hint: "turbo-12f, dark, dense, with a sector track" },
  { id: "brand", label: "Brand colours", hint: "The colours the factory drew for this project" },
]

const known = new Set<string>(mockDesigns.map((d) => d.id))

const storageKey = (conversation: string) => `t12.mock-design.${conversation}`

/** The design the person chose for this conversation, or "auto". Storage that cannot be read is no choice. */
export function readMockDesign(conversation: string): MockDesign {
  try {
    const v = window.localStorage.getItem(storageKey(conversation))
    return v && known.has(v) ? (v as MockDesign) : "auto"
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
