import { cn } from "@/lib/utils"

export type Sector = "pass" | "fail" | "todo"

/**
 * A run of sectors, one per step: driven and clean (green), driven and failed (red), not reached yet (dotted).
 * The dot marks where the person is now: the first sector not reached.
 */
export function SectorBar({ sectors, label, className }: { sectors: Sector[]; label: string; className?: string }) {
  const here = sectors.indexOf("todo")
  return (
    <div role="img" aria-label={label} className={cn("flex h-2.5 w-full items-center gap-0.5", className)}>
      {sectors.map((s, i) => (
        <span
          key={i}
          className={cn("relative h-full min-w-px flex-1", s === "pass" && "bg-success rounded-[2px]", s === "fail" && "bg-danger rounded-[2px]", s === "todo" && "track-dots")}
        >
          {i === here && <span aria-hidden className="bg-primary ring-background absolute top-1/2 left-0 size-2.5 -translate-y-1/2 rounded-full ring-2" />}
        </span>
      ))}
    </div>
  )
}
