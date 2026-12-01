import NumberFlow from "@number-flow/react"
import { CaretRight, Copy, Info, MagnifyingGlass, X } from "@phosphor-icons/react"
import { useLayoutEffect, useRef, useState, type ReactNode } from "react"
import { Link } from "react-router"

import { Button } from "@/components/optics/button"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { toast } from "@/components/optics/sonner"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { formatDuration } from "@/lib/format"
import { cn } from "@/lib/utils"

export function BentoGrid({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn("grid grid-cols-1 gap-4 @3xl/main:grid-cols-6 @5xl/main:grid-cols-12", className)}>{children}</div>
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

/** A card with a short title. `meta` sits beside the title in muted text (a count, a time range); `to` puts a chevron
 * on the right that opens the page with the detail; `info` is for the rare number that needs a sentence. */
export function Tile({
  title,
  info,
  icon,
  meta,
  to,
  action,
  className,
  children,
  id,
}: {
  title: string
  info?: ReactNode
  icon?: ReactNode
  meta?: ReactNode
  to?: string
  action?: ReactNode
  className?: string
  children: ReactNode
  id: string
}) {
  const heading = `${id}-title`
  return (
    <section aria-labelledby={heading} className={cn("bg-card flex min-w-0 flex-col gap-3 rounded-xl border p-4 shadow-xs", className)}>
      <div className="flex min-h-6 flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <h2 id={heading} className={cn("flex min-w-0 items-center gap-2 text-sm font-medium", icon ? "text-muted-foreground" : "text-foreground")}>
            {icon}
            <span className="truncate">{title}</span>
          </h2>
          {meta && <span className="text-muted-foreground text-xs tabular-nums">{meta}</span>}
          {info && <InfoTip label={title}>{info}</InfoTip>}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {action}
          {to && (
            <Tooltip>
              <TooltipTrigger
                render={<Link to={to} aria-label={`Open ${title}`} className="text-muted-foreground hover:text-foreground hover:bg-accent focus-visible:ring-ring/50 grid size-6 place-items-center rounded-md outline-none focus-visible:ring-2" />}
              >
                <CaretRight className="size-4" aria-hidden />
              </TooltipTrigger>
              <TooltipContent>Open {title}</TooltipContent>
            </Tooltip>
          )}
        </div>
      </div>
      {children}
    </section>
  )
}

/** Equal cells edge to edge across a Tile, split by hairlines: the Vercel analytics strip. */
export function MetricRow({ label, tabs = false, className, children }: { label: string; tabs?: boolean; className?: string; children: ReactNode }) {
  return (
    <div role={tabs ? "tablist" : "list"} aria-label={label} className={cn("-mx-4 grid grid-cols-2 border-y has-[>:nth-child(3):last-child]:grid-cols-3 @max-4xl/main:[&>*:last-child:nth-child(odd):not(:nth-child(3))]:col-span-2 [&>*]:border-r [&>*]:border-b [&>*:last-child]:border-r-0", className)}>
      {children}
    </div>
  )
}

/** One number in a MetricRow: a short label, the value, and a muted line under it. It is a tab when `onSelect` is
 * given, a link when `to` is, and shows `tip` on hover or focus. */
export function MetricCell({
  label,
  value,
  hint,
  tone,
  to,
  tip,
  selected,
  onSelect,
}: {
  label: string
  value: ReactNode
  hint?: ReactNode
  tone?: string
  to?: string
  tip?: ReactNode
  selected?: boolean
  onSelect?: () => void
}) {
  const body = (
    <>
      <span className="text-muted-foreground block text-xs">{label}</span>
      <span className={cn("mt-1 block text-2xl leading-tight font-semibold tabular-nums", tone)}>{value}</span>
      <span className="text-muted-foreground mt-0.5 block min-h-4 text-xs tabular-nums">{hint}</span>
      {selected && <span aria-hidden className="bg-foreground absolute inset-x-0 -bottom-px h-0.5" />}
    </>
  )
  const look = "focus-visible:ring-ring/50 relative block min-w-0 px-4 py-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset"
  const cell = onSelect ? (
    <button type="button" role="tab" aria-selected={selected} onClick={onSelect} className={cn(look, "hover:bg-accent/50", selected && "bg-accent/40")}>
      {body}
    </button>
  ) : to ? (
    <Link role="listitem" to={to} className={cn(look, "hover:bg-accent/50")}>
      {body}
    </Link>
  ) : (
    <div role="listitem" tabIndex={tip ? 0 : undefined} className={look}>
      {body}
    </div>
  )
  if (!tip) return cell
  return (
    <Tooltip>
      <TooltipTrigger render={cell} />
      <TooltipContent className="max-w-64 text-pretty">{tip}</TooltipContent>
    </Tooltip>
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
      <p className={cn("font-semibold tracking-tight tabular-nums", compact ? "text-2xl" : "text-2xl @5xl/main:text-3xl")}>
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
    <div role="group" aria-label={label} className="scroll-fade-x flex max-w-full min-w-0 gap-1.5">
      {options.map((o) => {
        const on = o.value === value
        return (
          <button
            key={o.value}
            type="button"
            aria-pressed={on}
            onClick={(e) => {
              onChange(o.value)
              e.currentTarget.scrollIntoView({ block: "nearest", inline: "nearest" })
            }}
            className={cn(
              "focus-visible:ring-ring/50 inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full border px-3 text-sm whitespace-nowrap outline-none transition-colors focus-visible:ring-2 focus-visible:ring-inset",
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
