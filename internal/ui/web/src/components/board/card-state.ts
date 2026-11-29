import type { BoardCard } from "@/api/types"
import type { OutcomeTone } from "@/components/project/outcome"

/** Where a card stands, in the words someone reading the board needs. */
export function cardState(card: Pick<BoardCard, "column" | "syncError">): { tone: OutcomeTone; label: string } {
  if (card.syncError) return { tone: "danger", label: "GitHub has not taken the latest change" }
  switch (card.column) {
    case "backlog":
      return { tone: "neutral", label: "Waiting to start" }
    case "implement":
      return { tone: "info", label: "Being built" }
    case "verify":
      return { tone: "warning", label: "Being checked" }
    case "done":
      return { tone: "success", label: "Done" }
  }
}
