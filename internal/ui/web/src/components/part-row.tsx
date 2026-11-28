import { StateChip, stateInfo, toneClasses } from "@/components/status"
import { cn } from "@/lib/utils"

export function PartRow({ title, lane, state, reason }: { title: string; lane: string; state: string; reason?: string }) {
  return (
    <li className={cn("bg-background flex min-w-0 flex-col gap-2 rounded-lg border border-l-4 px-3 py-2.5", toneClasses[stateInfo(state).tone].card)}>
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <p title={title} className="line-clamp-2 text-sm leading-snug font-medium break-words">
            {title}
          </p>
          <p className="text-muted-foreground mt-0.5 font-mono text-[0.6875rem]">{lane}</p>
        </div>
        <StateChip state={state} className="shrink-0" />
      </div>
      {reason && state === "Stuck: needs you" && (
        <p title={reason} className="text-muted-foreground line-clamp-3 text-xs break-words">
          {reason}
        </p>
      )}
    </li>
  )
}
