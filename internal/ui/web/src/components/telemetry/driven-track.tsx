import { cn } from "@/lib/utils"

/**
 * Progress as a track: the racing line is the part already driven and the marker is "you are here".
 * Dots mark what is left. Used for one measure per screen.
 */
export function DrivenTrack({ value, max, label, className }: { value: number; max: number; label: string; className?: string }) {
  const ratio = max > 0 ? Math.max(0, Math.min(1, value / max)) : 0
  return (
    <div role="img" aria-label={label} className={cn("relative flex h-5 items-center", className)}>
      <span className="track-dots absolute inset-x-0 h-1" aria-hidden />
      {ratio > 0 && (
        <>
          <span className="racing-line absolute left-0 h-2 rounded-full" style={{ width: `${ratio * 100}%` }} aria-hidden />
          <span className="bg-primary ring-background absolute size-3.5 -translate-x-1/2 rounded-full ring-2" style={{ left: `${Math.min(ratio, 0.985) * 100}%` }} aria-hidden />
        </>
      )}
    </div>
  )
}
