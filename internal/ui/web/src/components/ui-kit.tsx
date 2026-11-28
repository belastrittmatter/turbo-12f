import NumberFlow from "@number-flow/react"
import { Copy, Info, MagnifyingGlass, X } from "@phosphor-icons/react"
import { useLayoutEffect, useRef, useState, type ReactNode } from "react"

import { Button } from "@/components/optics/button"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { toast } from "@/components/optics/sonner"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { formatDuration } from "@/lib/format"
import { cn } from "@/lib/utils"

export function BentoGrid({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn("grid grid-cols-1 gap-4 md:grid-cols-6 xl:grid-cols-12", className)}>{children}</div>
}

export function InfoTip({ label, children, className }: { label: string; children: ReactNode; className?: string }) {
  const [open, setOpen] = useState(false)
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger
        render={
          <button
            type="button"
            aria-label={`About: ${label}`}
            onClick={() => setOpen((o) => !o)}
            className={cn("text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 grid size-6 shrink-0 place-items-center rounded-full outline-none focus-visible:ring-2", className)}
          />
        }
      >
        <Info className="size-4" aria-hidden />
      </TooltipTrigger>
      <TooltipContent className="text-pretty">{children}</TooltipContent>
    </Tooltip>
  )
}

export function Tile({
  title,
  info,
  icon,
  action,
  className,
  children,
  id,
}: {
  title: string
  info: ReactNode
  icon?: ReactNode
  action?: ReactNode
  className?: string
  children: ReactNode
  id: string
}) {
  const heading = `${id}-title`
  return (
    <section aria-labelledby={heading} className={cn("bg-card flex min-w-0 flex-col gap-3 rounded-xl border p-4 shadow-xs", className)}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <h2 id={heading} className="text-muted-foreground flex min-w-0 items-center gap-2 text-sm font-medium">
            {icon}
            <span className="truncate">{title}</span>
          </h2>
          <InfoTip label={title}>{info}</InfoTip>
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}

export function StatTile({
  label,
  info,
  value,
  text,
  kind = "count",
  seconds,
  hint,
  compact = false,
  className,
}: {
  label: string
  info: ReactNode
  value?: number
  text?: string
  kind?: "count" | "usd"
  seconds?: number
  hint?: string
  compact?: boolean
  className?: string
}) {
  return (
    <div className={cn("bg-card flex min-w-0 flex-col gap-1 rounded-xl border p-4 shadow-xs", className)}>
      <p className="text-muted-foreground flex items-center justify-between gap-1 text-sm">
        <span className="min-w-0">{label}</span>
        <InfoTip label={label}>{info}</InfoTip>
      </p>
      <p className={cn("font-semibold tracking-tight tabular-nums", compact ? "text-2xl" : "text-2xl xl:text-3xl")}>
        {text !== undefined ? (
          text
        ) : seconds !== undefined ? (
          formatDuration(seconds)
        ) : (
          <NumberFlow value={value ?? 0} locales="en-US" format={kind === "usd" ? { style: "currency", currency: "USD" } : { useGrouping: true }} />
        )}
      </p>
      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
    </div>
  )
}

export function SearchInput({ value, onChange, placeholder, label, className }: { value: string; onChange: (v: string) => void; placeholder: string; label: string; className?: string }) {
  return (
    <div className={cn("relative min-w-0", className)}>
      <MagnifyingGlass aria-hidden className="text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2" />
      <Input type="search" aria-label={label} value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} className="pr-8 pl-9" />
      {value && (
        <button type="button" aria-label="Clear search" onClick={() => onChange("")} className="text-muted-foreground hover:text-foreground absolute top-1/2 right-2 -translate-y-1/2 rounded p-1 outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
          <X className="size-3.5" aria-hidden />
        </button>
      )}
    </div>
  )
}

export type Chip<T extends string> = { value: T; label: string; count?: number }

export function Chips<T extends string>({ label, value, onChange, options }: { label: string; value: T; onChange: (v: T) => void; options: Chip<T>[] }) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1.5">
      {options.map((o) => {
        const on = o.value === value
        return (
          <button
            key={o.value}
            type="button"
            aria-pressed={on}
            onClick={() => onChange(o.value)}
            className={cn(
              "focus-visible:ring-ring/50 inline-flex h-8 items-center gap-1.5 rounded-full border px-3 text-sm outline-none transition-colors focus-visible:ring-2",
              on ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:text-foreground hover:bg-accent",
            )}
          >
            {o.label}
            {o.count !== undefined && <span className={cn("text-xs tabular-nums", on ? "opacity-70" : "opacity-60")}>{o.count}</span>}
          </button>
        )
      })}
    </div>
  )
}

export function ClampText({ text, title, lines = 3, className }: { text: string; title: string; lines?: 2 | 3 | 4; className?: string }) {
  const ref = useRef<HTMLParagraphElement>(null)
  const [clipped, setClipped] = useState(false)
  const [open, setOpen] = useState(false)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setClipped(el.scrollHeight > el.clientHeight + 1)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [text])

  const clamp = lines === 2 ? "line-clamp-2" : lines === 4 ? "line-clamp-4" : "line-clamp-3"
  return (
    <div className={cn("min-w-0", className)}>
      <p ref={ref} className={cn("break-words text-pretty", clamp)}>
        {text}
      </p>
      {clipped && (
        <button type="button" onClick={() => setOpen(true)} className="text-muted-foreground hover:text-foreground mt-1 rounded text-xs font-medium underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
          Show more
        </button>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogPopup className="sm:max-w-2xl" containerClassName="gap-4 pb-6 sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle className="pr-8">{title}</DialogTitle>
            <DialogDescription className="sr-only">Full text</DialogDescription>
          </DialogHeader>
          <p className="max-h-[60dvh] overflow-y-auto text-sm leading-relaxed break-words whitespace-pre-wrap">{text}</p>
        </DialogPopup>
      </Dialog>
    </div>
  )
}

export function CopyButton({ text, label }: { text: string; label: string }) {
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={label}
      onClick={() => {
        void navigator.clipboard.writeText(text).then(
          () => toast.success("Copied."),
          () => toast.error("Could not copy."),
        )
      }}
    >
      <Copy aria-hidden />
    </Button>
  )
}

export function Meter({ value, max, tone = "bg-foreground", className }: { value: number; max: number; tone?: string; className?: string }) {
  const pct = max > 0 ? Math.min(100, (value / max) * 100) : 0
  return (
    <div className={cn("bg-muted h-2 w-full overflow-hidden rounded-full", className)}>
      <div className={cn("h-full rounded-full", tone)} style={{ width: `${pct}%` }} />
    </div>
  )
}
