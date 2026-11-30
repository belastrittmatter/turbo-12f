import type { BoardCard } from "@/api/types"
import type { OutcomeTone } from "@/components/project/outcome"

export type BoardView = "client" | "factory"

const clientWords = { backlog: "Waiting for the team to pick it up", implement: "The team is working on it", verify: "Being checked", done: "Done" } as const
const factoryWords = { backlog: "Waiting to start", implement: "Being built", verify: "Being checked", done: "Done" } as const

/** Where a card stands, in the words the person reading the board needs: the run's own words when it has one. */
export function cardState(card: Pick<BoardCard, "column" | "syncError" | "run" | "ready">, view: BoardView = "factory"): { tone: OutcomeTone; label: string } {
  if (card.syncError && view === "factory") return { tone: "danger", label: "GitHub has not taken the latest change" }
  const run = card.run
  if (run && card.column !== "done") {
    if (run.stuck && !run.running) return { tone: "danger", label: run.words }
    if (run.stage >= 4) return { tone: "success", label: run.words }
    return { tone: run.running ? "info" : "neutral", label: run.words }
  }
  if (card.ready && card.column === "backlog" && view === "factory") return { tone: "neutral", label: "Ready for the factory to pick up" }
  const words = view === "client" ? clientWords : factoryWords
  switch (card.column) {
    case "backlog":
      return { tone: "neutral", label: words.backlog }
    case "implement":
      return { tone: "info", label: words.implement }
    case "verify":
      return { tone: "warning", label: words.verify }
    case "done":
      return { tone: "success", label: words.done }
  }
}
