import { useEffect, useState } from "react"
import { useLocation } from "react-router"

import { conversationPath, type EvidenceSection } from "@/lib/request-tabs"

/** The link to a piece of proof: the detailed view of an evidence tab, scrolled to one item. */
export function proofPath(conversation: string, tab: EvidenceSection, item: string): string {
  return `${conversationPath(conversation, `evidence/${tab}`, true)}#${encodeURIComponent(item)}`
}

/** The id the address points at. Once `ready`, the page scrolls to the element that carries it. */
export function useAnchor(ready: boolean): string {
  const { hash } = useLocation()
  const id = decodeURIComponent(hash.slice(1))
  useEffect(() => {
    if (!ready || !id) return
    document.getElementById(id)?.scrollIntoView({ block: "center" })
  }, [ready, id])
  return id
}

/** A short list that shows its first `limit` items until the reader asks for the rest. */
export function useCapped<T>(items: T[], limit: number): { visible: T[]; hidden: number; open: boolean; toggle: () => void } {
  const [open, setOpen] = useState(false)
  const visible = open ? items : items.slice(0, limit)
  return { visible, hidden: items.length - visible.length, open, toggle: () => setOpen((o) => !o) }
}
