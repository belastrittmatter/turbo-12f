import { cn } from "@/lib/utils"

/** Two letters for a person, from a name or an email. Decorative: the name is always written beside it. */
export function Initials({ label, className }: { label: string; className?: string }) {
  const parts = label.replace(/@.*$/, "").split(/[\s._-]+/).filter(Boolean)
  const text = ((parts[0]?.[0] ?? "?") + (parts.length > 1 ? (parts[1]?.[0] ?? "") : "")).toUpperCase()
  return (
    <span aria-hidden className={cn("bg-secondary text-secondary-foreground grid size-8 shrink-0 place-items-center rounded-full border text-xs font-semibold", className)}>
      {text}
    </span>
  )
}
