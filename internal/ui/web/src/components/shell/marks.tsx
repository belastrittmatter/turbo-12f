import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

/** The edge of a row: the striped kerb when the row waits on a person, else the orchid bar when it is where you are. */
export function RowEdge({ active, needs }: { active: boolean; needs: boolean }) {
  if (!needs && !active) return null
  return <span aria-hidden className={cn("absolute inset-y-1.5 left-0 w-[3px] rounded-full", needs ? "kerb" : "bg-primary")} />
}

/** How many things under a row wait on a person: a short kerb stripe and the count. */
export function NeedsCount({ count, label }: { count: number; label: string }) {
  return (
    <Tip label={`${count} ${label}`}>
      <span className="inline-flex shrink-0 items-center gap-1.5">
        <span aria-hidden className="kerb h-3.5 w-[3px] rounded-full" />
        <span className="text-xs font-semibold tabular-nums">
          {count}
          <span className="sr-only"> {label}</span>
        </span>
      </span>
    </Tip>
  )
}

/** Marks a project that does not exist yet. Dashed, because it is only an outline of the project to come. */
export function DraftPill({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "text-muted-foreground inline-flex h-[1.125rem] shrink-0 items-center rounded-full border border-dashed border-current/40 px-1.5 text-[0.625rem] leading-none font-medium",
        className,
      )}
    >
      Draft
    </span>
  )
}
