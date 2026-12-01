import { MapPin } from "@phosphor-icons/react"
import { useMemo, useState } from "react"

import { Badge } from "@/components/optics/badge"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Tip, Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { Chips } from "@/components/ui-kit"
import { formatNumber } from "@/lib/format"
import { CompareViewer } from "./compare-viewer"
import { DeviceGlyph, deviceLabel, deviceOf, evidenceUrl, findingOf, pairAlt, pairTitle, sizeOf, type Device, type Pair, type Side } from "./pairs"
import { usePins } from "./pins"
import { ShotImage } from "./shot"

type DeviceFilter = Device | "all"

function Shot({ src, side, alt, title, onOpen }: { src: string; side: Side; alt: string; title: string; onOpen: () => void }) {
  return (
    <div className="min-w-0">
      <p className="text-muted-foreground mb-1 text-xs font-medium">{side === "before" ? "Before" : "After"}</p>
      <button
        type="button"
        onClick={onOpen}
        aria-label={`Compare before and after: ${title}`}
        className="bg-muted focus-visible:ring-ring/50 block aspect-[4/3] w-full cursor-zoom-in overflow-hidden rounded-lg border outline-none focus-visible:ring-2"
      >
        <ShotImage src={src} alt={alt} compact />
      </button>
    </div>
  )
}

const allScreens = "__all__"
const otherScreens = "Other changes"
const screenOf = (p: Pair) => p.screen || otherScreens

export function Gallery({ id, project, pairs, detailed }: { id: string; project: string; pairs: Pair[]; detailed: boolean }) {
  const pins = usePins()
  const [device, setDevice] = useState<DeviceFilter>("all")
  const [screen, setScreen] = useState(allScreens)
  const [open, setOpen] = useState<number | null>(null)

  const counts = useMemo(() => {
    const c: Record<DeviceFilter, number> = { all: pairs.length, phone: 0, tablet: 0, desktop: 0, other: 0 }
    for (const p of pairs) c[deviceOf(p)]++
    return c
  }, [pairs])
  const screens = useMemo(() => [...new Set(pairs.map((p) => screenOf(p)))].sort(), [pairs])
  const screenItems = [{ value: allScreens, label: "All screens" }, ...screens.map((s) => ({ value: s, label: s }))]
  const shown = pairs.filter((p) => (device === "all" || deviceOf(p) === device) && (screen === allScreens || (screenOf(p)) === screen))
  const groups = [...Map.groupBy(shown, (p) => screenOf(p)).entries()]
  const options = (["all", "phone", "tablet", "desktop", "other"] as DeviceFilter[]).filter((d) => d === "all" || counts[d] > 0).map((d) => ({ value: d, label: d === "all" ? "All devices" : deviceLabel[d], count: counts[d] }))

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
            <ul className="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(18rem,1fr))]">
              {list.map((p) => {
                const i = pairs.indexOf(p)
                const d = deviceOf(p)
                const Glyph = DeviceGlyph[d]
                return (
                  <li key={`${p.before}-${p.after}`} className="bg-background rounded-xl border p-3">
                    <p className="mb-2 flex flex-wrap items-center gap-2 text-sm">
                      <Glyph className="size-4" aria-hidden />
                      {detailed ? (
                        <Tip label={<span className="font-mono text-[0.6875rem] break-all">{p.before}<br />{p.after}</span>}>
                          <span tabIndex={0} className="font-medium outline-none">{sizeOf(p) || deviceLabel[d]}</span>
                        </Tip>
                      ) : (
                        <span className="font-medium">{sizeOf(p) || deviceLabel[d]}</span>
                      )}
                      {!p.predicted && (
                        <Tooltip>
                          <TooltipTrigger render={<Badge variant="outline" tabIndex={0} />}>not in the plan</TooltipTrigger>
                          <TooltipContent className="max-w-80">{findingOf(p)}</TooltipContent>
                        </Tooltip>
                      )}
                      {pins.count(p) > 0 && (
                        <span className="text-muted-foreground ml-auto inline-flex items-center gap-1 text-xs tabular-nums">
                          <MapPin className="size-3.5" aria-hidden />
                          {pins.count(p)}
                          <span className="sr-only">{pins.count(p) === 1 ? "comment" : "comments"}</span>
                        </span>
                      )}
                    </p>
                    <div className="grid grid-cols-2 gap-3">
                      {(["before", "after"] as const).map((side) => (
                        <Shot key={side} src={evidenceUrl(id, p[side])} side={side} alt={pairAlt(p, side)} title={pairTitle(p)} onOpen={() => setOpen(i)} />
                      ))}
                    </div>
                  </li>
                )
              })}
            </ul>
          </section>
        ))}
      </div>
      {open !== null && pairs[open] && <CompareViewer id={id} project={project} pairs={pairs} index={open} pins={pins} onIndex={setOpen} onClose={() => setOpen(null)} />}
    </div>
  )
}
