import { ArrowLeft, ArrowRight, DeviceMobile, DeviceTablet, Images, Laptop } from "@phosphor-icons/react"
import { useMemo, useState } from "react"

import type { ReleasePage } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Chips } from "@/components/ui-kit"
import { formatNumber } from "@/lib/format"

type Pair = ReleasePage["pairs"][number]
type Device = "all" | "phone" | "tablet" | "desktop" | "other"

const deviceOf = (p: Pair): Exclude<Device, "all"> => (p.width <= 0 ? "other" : p.width <= 600 ? "phone" : p.width <= 1024 ? "tablet" : "desktop")
const deviceLabel: Record<Exclude<Device, "all">, string> = { phone: "Phone", tablet: "Tablet", desktop: "Desktop", other: "Other" }
const DeviceGlyph = { phone: DeviceMobile, tablet: DeviceTablet, desktop: Laptop, other: Images }
const evidence = (id: string, name: string) => `/api/c/${id}/evidence/${encodeURIComponent(name)}`

function Viewer({ id, pairs, index, setIndex }: { id: string; pairs: Pair[]; index: number | null; setIndex: (i: number | null) => void }) {
  const [mode, setMode] = useState<"before" | "after" | "side" | "slide">("side")
  const [slide, setSlide] = useState(50)
  const p = index === null ? null : pairs[index]
  const before = p ? evidence(id, p.before) : ""
  const after = p ? evidence(id, p.after) : ""
  return (
    <Dialog open={p !== null} onOpenChange={(o) => !o && setIndex(null)}>
      <DialogPopup className="sm:max-w-6xl" containerClassName="gap-3 pb-5 sm:max-w-6xl">
        <DialogHeader>
          <DialogTitle className="pr-8">{p ? label(p) : ""}</DialogTitle>
          <DialogDescription className="sr-only">Compare the screen before and after</DialogDescription>
        </DialogHeader>
        {p && index !== null && (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Chips label="View" value={mode} onChange={setMode} options={[{ value: "before", label: "Before" }, { value: "after", label: "After" }, { value: "side", label: "Side by side" }, { value: "slide", label: "Slider" }]} />
              <div className="ml-auto flex items-center gap-1">
                <Button variant="outline" size="icon" aria-label="Previous screen" disabled={index === 0} onClick={() => setIndex(index - 1)}>
                  <ArrowLeft aria-hidden />
                </Button>
                <span className="text-muted-foreground px-2 text-xs tabular-nums">
                  {index + 1} / {pairs.length}
                </span>
                <Button variant="outline" size="icon" aria-label="Next screen" disabled={index === pairs.length - 1} onClick={() => setIndex(index + 1)}>
                  <ArrowRight aria-hidden />
                </Button>
              </div>
            </div>
            <div className="bg-muted max-h-[68dvh] overflow-auto rounded-lg border p-2">
              {mode === "side" ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <figure>
                    <figcaption className="text-muted-foreground mb-1 text-xs font-medium">Before</figcaption>
                    <img src={before} alt={`${label(p)} before`} className="mx-auto max-h-[60dvh] w-auto max-w-full rounded border bg-white object-contain" />
                  </figure>
                  <figure>
                    <figcaption className="text-muted-foreground mb-1 text-xs font-medium">After</figcaption>
                    <img src={after} alt={`${label(p)} after`} className="mx-auto max-h-[60dvh] w-auto max-w-full rounded border bg-white object-contain" />
                  </figure>
                </div>
              ) : mode === "slide" ? (
                <div>
                  <div className="relative mx-auto w-fit max-w-full">
                    <img src={after} alt={`${label(p)} after`} className="block max-h-[58dvh] w-auto max-w-full rounded border bg-white" />
                    <img src={before} alt={`${label(p)} before`} className="absolute inset-0 block size-full rounded border bg-white object-fill" style={{ clipPath: `inset(0 ${100 - slide}% 0 0)` }} />
                  </div>
                  <label className="mt-3 flex items-center gap-3 text-xs">
                    <span>Before</span>
                    <input type="range" min={0} max={100} value={slide} onChange={(e) => setSlide(Number(e.target.value))} aria-label="Reveal before and after" className="flex-1" />
                    <span>After</span>
                  </label>
                </div>
              ) : (
                <img src={mode === "before" ? before : after} alt={`${label(p)} ${mode}`} className="mx-auto max-h-[62dvh] w-auto max-w-full rounded border bg-white object-contain" />
              )}
            </div>
          </>
        )}
      </DialogPopup>
    </Dialog>
  )
}

function Shot({ src, label, alt, onOpen }: { src: string; label: string; alt: string; onOpen: () => void }) {
  return (
    <div className="min-w-0">
      <p className="text-muted-foreground mb-1 text-xs font-medium">{label}</p>
      <button type="button" onClick={onOpen} aria-label={`Open viewer: ${alt}`} className="bg-muted focus-visible:ring-ring/50 block aspect-[4/3] w-full cursor-zoom-in overflow-hidden rounded-lg border outline-none focus-visible:ring-2">
        <img src={src} alt={alt} loading="lazy" className="size-full object-contain" />
      </button>
    </div>
  )
}

const allScreens = "__all__"
const otherScreens = "Other changes"
const screenOf = (p: Pair) => p.screen || otherScreens

/** A screen the plan did not name arrives as one long sentence; the screen and size are in its first words. */
const screenAt = /^(\S+) at (\d+)x(\d+)\b/
function tidy(p: Pair): Pair {
  if (p.predicted) return p
  const m = screenAt.exec(p.screen || p.what)
  return m ? { ...p, screen: m[1] ?? p.screen, width: p.width || Number(m[2]), height: p.height || Number(m[3]) } : p
}
const label = (p: Pair) => (p.screen && p.width > 0 ? `${p.screen} at ${formatNumber(p.width)} × ${formatNumber(p.height)}` : p.what)

export function Gallery({ id, pairs: raw, detailed }: { id: string; pairs: Pair[]; detailed: boolean }) {
  const pairs = useMemo(() => raw.map(tidy), [raw])
  const [device, setDevice] = useState<Device>("all")
  const [screen, setScreen] = useState(allScreens)
  const [open, setOpen] = useState<number | null>(null)

  const counts = useMemo(() => {
    const c: Record<Device, number> = { all: pairs.length, phone: 0, tablet: 0, desktop: 0, other: 0 }
    for (const p of pairs) c[deviceOf(p)]++
    return c
  }, [pairs])
  const screens = useMemo(() => [...new Set(pairs.map((p) => screenOf(p)))].sort(), [pairs])
  const screenItems = [{ value: allScreens, label: "All screens" }, ...screens.map((s) => ({ value: s, label: s }))]
  const shown = pairs.filter((p) => (device === "all" || deviceOf(p) === device) && (screen === allScreens || (screenOf(p)) === screen))
  const groups = [...Map.groupBy(shown, (p) => screenOf(p)).entries()]
  const options = (["all", "phone", "tablet", "desktop", "other"] as Device[]).filter((d) => d === "all" || counts[d] > 0).map((d) => ({ value: d, label: d === "all" ? "All devices" : deviceLabel[d], count: counts[d] }))

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <Chips label="Device" value={device} onChange={setDevice} options={options} />
        <Select value={screen} onValueChange={(v) => setScreen(String(v))} items={screenItems}>
          <SelectTrigger aria-label="Screen" className="w-full sm:w-56">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {screenItems.map((i) => (
              <SelectItem key={i.value} value={i.value}>
                {i.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {shown.length === 0 && <p className="text-muted-foreground py-6 text-center text-sm">No screens match.</p>}
      <div className="space-y-6">
        {groups.map(([name, list]) => (
          <section key={name} aria-label={name}>
            <h3 className="mb-2 flex items-center gap-2 text-sm font-semibold">
              <span className={name === otherScreens ? undefined : "font-mono"}>{name}</span>
              <span className="text-muted-foreground text-xs font-normal tabular-nums">{formatNumber(list.length)}</span>
            </h3>
            <ul className="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(22rem,1fr))]">
              {list.map((p) => {
                const i = pairs.indexOf(p)
                const d = deviceOf(p)
                const Glyph = DeviceGlyph[d]
                return (
                  <li key={`${p.before}-${p.after}`} className="bg-background rounded-xl border p-3">
                    <p className="mb-2 flex flex-wrap items-center gap-2 text-sm">
                      <Glyph className="size-4" aria-hidden />
                      <span className="font-medium">{p.width > 0 ? `${formatNumber(p.width)} × ${formatNumber(p.height)}` : deviceLabel[d]}</span>
                      {!p.predicted && <Badge variant="outline">not in the plan</Badge>}
                    </p>
                    {!p.predicted && <p className="text-muted-foreground mb-2 line-clamp-2 text-xs text-pretty">{p.what}</p>}
                    <div className="grid grid-cols-2 gap-3">
                      <Shot src={evidence(id, p.before)} label="Before" alt={`${label(p)} before`} onOpen={() => setOpen(i)} />
                      <Shot src={evidence(id, p.after)} label="After" alt={`${label(p)} after`} onOpen={() => setOpen(i)} />
                    </div>
                    {detailed && (
                      <p className="text-muted-foreground mt-2 font-mono text-[0.6875rem] break-all">
                        {p.before}
                        <br />
                        {p.after}
                      </p>
                    )}
                  </li>
                )
              })}
            </ul>
          </section>
        ))}
      </div>
      <Viewer id={id} pairs={pairs} index={open} setIndex={setOpen} />
    </div>
  )
}
