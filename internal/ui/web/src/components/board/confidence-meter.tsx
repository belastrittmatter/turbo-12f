import { confidenceLabels } from "@/lib/board"
import { cn } from "@/lib/utils"

const tones = ["", "bg-rose-500", "bg-amber-500", "bg-yellow-500", "bg-lime-500", "bg-emerald-500"]

export function ConfidenceMeter({ value, className }: { value: number; className?: string }) {
  const level = Math.min(5, Math.max(0, Math.round(value)))
  return (
    <div
      role="meter"
      aria-label="Confidence"
      aria-valuemin={0}
      aria-valuemax={5}
      aria-valuenow={level}
      aria-valuetext={`${level} of 5: ${confidenceLabels[level]}`}
      title={`Confidence ${level} of 5: ${confidenceLabels[level]}`}
      className={cn("flex items-center gap-[3px]", className)}
    >
      {[1, 2, 3, 4, 5].map((n) => (
        <span key={n} aria-hidden className={cn("h-1.5 w-3.5 rounded-full", n <= level ? tones[level] : "bg-foreground/12")} />
      ))}
    </div>
  )
}
