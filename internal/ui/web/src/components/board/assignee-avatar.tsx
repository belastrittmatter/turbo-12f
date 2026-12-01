import { Robot } from "@phosphor-icons/react"

import type { BoardAssignee } from "@/api/types"
import { assigneeView, initials } from "@/lib/board"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const palette = [
  "bg-chart-2/20 text-chart-2",
  "bg-chart-3/20 text-chart-3",
  "bg-chart-4/20 text-chart-4",
  "bg-chart-5/20 text-chart-5",
  "bg-muted text-muted-foreground",
]

function hue(id: string): string {
  let h = 0
  for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return palette[h % palette.length] ?? ""
}

export function AssigneeAvatar({ id, assignees, size = "sm", className }: { id: string; assignees: BoardAssignee[]; size?: "sm" | "md"; className?: string }) {
  const who = assigneeView(id, assignees)
  const box = size === "md" ? "size-7 text-[0.7rem]" : "size-5 text-[0.6rem]"
  if (who.kind === "none") {
    return (
      <Tip label="Unassigned">
        <span role="img" aria-label="Unassigned" className={cn("border-foreground/25 shrink-0 rounded-full border border-dashed", box, className)} />
      </Tip>
    )
  }
  return (
    <Tip label={who.name}>
      <span
        role="img"
        aria-label={`Assigned to ${who.name}`}
        className={cn("grid shrink-0 place-items-center rounded-full font-medium", box, who.kind === "agent" ? "bg-info text-background" : hue(id), className)}
      >
        {who.kind === "agent" ? <Robot className={size === "md" ? "size-4" : "size-3"} weight="fill" aria-hidden /> : initials(who.name)}
      </span>
    </Tip>
  )
}
