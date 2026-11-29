import { Robot } from "@phosphor-icons/react"

import type { BoardAssignee } from "@/api/types"
import { assigneeView, initials } from "@/lib/board"
import { cn } from "@/lib/utils"

const palette = [
  "bg-sky-500/20 text-sky-800 dark:text-sky-200",
  "bg-violet-500/20 text-violet-800 dark:text-violet-200",
  "bg-rose-500/20 text-rose-800 dark:text-rose-200",
  "bg-teal-500/20 text-teal-800 dark:text-teal-200",
  "bg-orange-500/20 text-orange-800 dark:text-orange-200",
  "bg-fuchsia-500/20 text-fuchsia-800 dark:text-fuchsia-200",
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
    return <span role="img" aria-label="Unassigned" title="Unassigned" className={cn("border-foreground/25 shrink-0 rounded-full border border-dashed", box, className)} />
  }
  return (
    <span
      role="img"
      aria-label={`Assigned to ${who.name}`}
      title={who.name}
      className={cn("grid shrink-0 place-items-center rounded-full font-medium", box, who.kind === "agent" ? "bg-sky-600 text-white" : hue(id), className)}
    >
      {who.kind === "agent" ? <Robot className={size === "md" ? "size-4" : "size-3"} weight="fill" aria-hidden /> : initials(who.name)}
    </span>
  )
}
